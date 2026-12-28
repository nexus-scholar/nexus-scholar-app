//go:build windows

package pdfreader

import (
	"app/internal/localauth"
	"app/internal/workspace"
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"image"
	"image/png"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	documents "github.com/nexus-scholar/scholar-documents"
	"go.laravel.com/inertia"
	"go.laravel.com/routing"
	"go.laravel.com/web"
	"golang.org/x/sys/windows"
)

var errReaderSize = errors.New("page dimensions exceed reader limits")

type store interface {
	SavePersonalEvidence(context.Context, string, string, json.RawMessage, string) (workspace.PersonalEvidence, error)
	PersonalEvidence(context.Context, string, string) (workspace.PersonalEvidence, error)
	ListPersonalEvidence(context.Context, string) ([]workspace.PersonalEvidence, error)
	RelocatePersonalEvidence(context.Context, string, string, string) error
}
type security interface {
	Handle(*web.Request, web.Next) *web.Response
}
type session struct {
	actor, path string
	doc         *documents.Document
	frame       *documents.PageFrame
	token       string
	touched     time.Time
	timer       *time.Timer
}
type handler struct {
	mu       sync.Mutex
	sessions map[string]*session
	store    store
	security security
}
type command struct {
	Path    string `json:"path"`
	ID      string `json:"id"`
	Session string `json:"session"`
	Frame   string `json:"frame"`
	Page    int    `json:"page"`
	Width   int    `json:"width"`
	X1      int    `json:"x1"`
	Y1      int    `json:"y1"`
	X2      int    `json:"x2"`
	Y2      int    `json:"y2"`
	Note    string `json:"note"`
}

func Register(r *routing.Router, b security, raw any) {
	s, ok := raw.(store)
	if !ok {
		return
	}
	h := &handler{sessions: map[string]*session{}, store: s, security: b}
	protect := func(fn web.Handler) web.Handler {
		return func(r *web.Request) *web.Response { return b.Handle(r, web.Next(fn)) }
	}
	r.Get("/research/reader", protect(func(*web.Request) *web.Response { return inertia.Render("Reader", nil) }))
	r.Get("/api/v1/research/reader/library", protect(h.library))
	r.Limits(web.Limits{Body: 32 << 10}).Post("/api/v1/research/reader/{action}", protect(h.action))
}
func response(v any) *web.Response { return web.JSON(v).WithHeader("Cache-Control", "no-store") }
func failure(status int, message string) *web.Response {
	return response(map[string]any{"detail": map[string]string{"message": message}}).WithStatus(status)
}
func token() (string, error) {
	var b [24]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}
func (h *handler) library(r *web.Request) *web.Response {
	items, err := h.store.ListPersonalEvidence(r, localauth.Actor(r))
	if err != nil {
		return failure(500, "Could not read the personal library.")
	}
	result := make([]map[string]any, 0, len(items))
	for _, e := range items {
		var loc documents.VisualLocator
		if json.Unmarshal(e.Locator, &loc) != nil {
			continue
		}
		result = append(result, map[string]any{"id": e.ID, "name": filepath.Base(e.Path), "page": loc.Page, "note": e.Note})
	}
	return response(map[string]any{"items": result})
}
func (h *handler) action(r *web.Request) *web.Response {
	actor := localauth.Actor(r)
	if actor == "" {
		return failure(401, "Local session required.")
	}
	var in command
	dec := json.NewDecoder(r.Body)
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil {
		return failure(400, "Invalid reader request.")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	for id, s := range h.sessions {
		if time.Since(s.touched) > 30*time.Minute {
			if s.timer != nil {
				s.timer.Stop()
			}
			s.doc.Close()
			delete(h.sessions, id)
		}
	}
	switch r.PathValue("action") {
	case "open", "reopen":
		var e workspace.PersonalEvidence
		var loc documents.VisualLocator
		path := strings.Trim(strings.TrimSpace(in.Path), "\"")
		if r.PathValue("action") == "reopen" {
			var err error
			e, err = h.store.PersonalEvidence(r, actor, in.ID)
			if err != nil {
				return failure(404, "Evidence not found.")
			}
			if json.Unmarshal(e.Locator, &loc) != nil {
				return failure(409, "The saved selection is invalid.")
			}
			if path == "" {
				path = e.Path
			}
		}
		if !localPDF(path) {
			if r.PathValue("action") == "reopen" {
				return failure(422, "The saved source is unavailable. Use Locate original to choose an identical local PDF.")
			}
			return failure(400, "Choose an existing local PDF using its absolute path.")
		}
		if len(h.sessions) >= 8 {
			return failure(429, "Close a reader before opening another PDF.")
		}
		doc, err := documents.Open(path)
		if err != nil {
			if errors.Is(err, documents.ErrEngineUnavailable) {
				return failure(503, "PDF reader unavailable. Install a compatible PDFium library and set SCHOLAR_PDFIUM_DLL, then restart.")
			}
			return failure(422, "Could not open this PDF. Check that the file is available and readable.")
		}
		page := 1
		if e.ID != "" {
			page = loc.Page
		}
		width, minWidth, maxWidth, err := fittingWidth(doc, page, 900)
		if err != nil {
			doc.Close()
			if errors.Is(err, errReaderSize) {
				return failure(422, "This page cannot be rendered within the reader's size limits.")
			}
			return failure(422, "Could not inspect the page. Check that the source is available and unchanged.")
		}
		if r.PathValue("action") == "reopen" {
			if _, frame, err := doc.RenderPageAtWidth(loc.Page, width); err != nil {
				doc.Close()
				return failure(409, "The saved source could not be verified.")
			} else if _, err = doc.Project(frame, loc); err != nil {
				doc.Close()
				return failure(409, "This file does not match the saved source or selection. Locate the identical original.")
			}
			if path != e.Path {
				if err = h.store.RelocatePersonalEvidence(r, actor, e.ID, path); err != nil {
					doc.Close()
					return failure(500, "Could not update the source location.")
				}
			}
		}
		id, err := token()
		if err != nil {
			doc.Close()
			return failure(500, "Could not open reader.")
		}
		if r.Context().Err() != nil {
			doc.Close()
			return failure(408, "Reader request ended before opening the PDF.")
		}
		h.sessions[id] = &session{actor: actor, path: path, doc: doc, touched: time.Now()}
		h.scheduleExpiry(id, 30*time.Minute)
		return response(map[string]any{"session": id, "name": filepath.Base(path), "pages": doc.PageCount(), "page": page, "width": width, "min_width": minWidth, "max_width": maxWidth, "evidence": e.ID, "note": e.Note})
	case "render":
		s := h.sessions[in.Session]
		if s == nil || s.actor != actor {
			return failure(404, "Reader session expired. Open the PDF again.")
		}
		s.touched = time.Now()
		width, minWidth, maxWidth, err := fittingWidth(s.doc, in.Page, in.Width)
		if err != nil {
			s.frame = nil
			if errors.Is(err, errReaderSize) {
				return failure(422, "This page cannot be rendered within the reader's size limits.")
			}
			return failure(422, "Could not inspect the page. Check that the source is available and unchanged.")
		}
		im, frame, err := s.doc.RenderPageAtWidth(in.Page, width)
		if err != nil {
			s.frame = nil
			return failure(422, "Could not render this page. Check the source is unchanged.")
		}
		s.frame = frame
		s.token, err = token()
		if err != nil {
			return failure(500, "Could not render this page.")
		}
		var buf bytes.Buffer
		if png.Encode(&buf, im) != nil {
			return failure(500, "Could not render this page.")
		}
		result := map[string]any{"frame": s.token, "image": buf.Bytes(), "width": im.Bounds().Dx(), "height": im.Bounds().Dy(), "min_width": minWidth, "max_width": maxWidth}
		if in.ID != "" {
			e, err := h.store.PersonalEvidence(r, actor, in.ID)
			if err != nil {
				return failure(404, "Evidence not found.")
			}
			var loc documents.VisualLocator
			if json.Unmarshal(e.Locator, &loc) != nil {
				return failure(409, "Saved selection is invalid.")
			}
			if loc.Page == in.Page {
				rect, err := s.doc.Project(frame, loc)
				if err != nil {
					return failure(409, "Source changed. Locate the identical original.")
				}
				result["selection"] = []int{rect.Min.X, rect.Min.Y, rect.Max.X, rect.Max.Y}
			}
		}
		return response(result)
	case "save":
		s := h.sessions[in.Session]
		if s == nil || s.actor != actor {
			return failure(404, "Reader session expired. Open the PDF again.")
		}
		s.touched = time.Now()
		if s.frame == nil || s.token != in.Frame {
			return failure(409, "The page changed. Mark the area again.")
		}
		if len(in.Note) > 16384 {
			return failure(400, "Private note is too long.")
		}
		loc, err := s.doc.MarkPixels(s.frame, image.Rect(in.X1, in.Y1, in.X2, in.Y2))
		if err != nil {
			return failure(409, "Could not verify the selection. Check the source and mark the area again.")
		}
		data, err := json.Marshal(loc)
		if err != nil {
			return failure(500, "Could not save evidence.")
		}
		e, err := h.store.SavePersonalEvidence(r, actor, s.path, data, in.Note)
		if err != nil {
			return failure(500, "Could not save evidence.")
		}
		s.frame = nil
		return response(map[string]any{"id": e.ID})
	case "close":
		s := h.sessions[in.Session]
		if s == nil || s.actor != actor {
			return failure(404, "Reader session expired.")
		}
		if s.timer != nil {
			s.timer.Stop()
		}
		s.doc.Close()
		delete(h.sessions, in.Session)
		return response(map[string]bool{"closed": true})
	default:
		return failure(http.StatusNotFound, "Reader action not found.")
	}
}

func localPDF(path string) bool {
	if !filepath.IsAbs(path) || !strings.EqualFold(filepath.Ext(path), ".pdf") {
		return false
	}
	volume := filepath.VolumeName(path)
	if len(volume) != 2 || volume[1] != ':' {
		return false
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return false
	}
	volume = filepath.VolumeName(resolved)
	if len(volume) != 2 || volume[1] != ':' {
		return false
	}
	root, err := windows.UTF16PtrFromString(volume + `\`)
	if err != nil {
		return false
	}
	kind := windows.GetDriveType(root)
	if kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
		return false
	}
	info, err := os.Stat(resolved)
	return err == nil && info.Mode().IsRegular()
}

func (h *handler) scheduleExpiry(id string, delay time.Duration) {
	s := h.sessions[id]
	s.timer = time.AfterFunc(delay, func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		current := h.sessions[id]
		if current == nil {
			return
		}
		remaining := 30*time.Minute - time.Since(current.touched)
		if remaining > 0 {
			h.scheduleExpiry(id, remaining)
			return
		}
		current.doc.Close()
		delete(h.sessions, id)
	})
}

// Match Documents' raster bounds before allocating or rendering a frame.
func fittingWidth(doc *documents.Document, page, requested int) (int, int, int, error) {
	if requested < 1 || requested > 2400 {
		return 0, 0, 0, errReaderSize
	}
	info, err := doc.PageInfo(page)
	if err != nil {
		return 0, 0, 0, err
	}
	first, last := 0, 0
	for width := 1; width <= 2400; width++ {
		height := int(float32(width)*info.HeightPageUnits/info.WidthPageUnits + .5)
		if height >= 1 && height <= 10000 {
			if first == 0 {
				first = width
			}
			last = width
		}
	}
	if first == 0 {
		return 0, 0, 0, errReaderSize
	}
	maxWidth := min(1500, last)
	if maxWidth < first {
		maxWidth = last
	}
	minWidth := min(600, maxWidth/2)
	if maxWidth >= 900 {
		minWidth = 600
	}
	minWidth = max(1, minWidth, first)
	return max(minWidth, min(requested, maxWidth)), minWidth, maxWidth, nil
}
