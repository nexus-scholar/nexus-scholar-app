package feature_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"app/internal/workspace"
)

// A reader must be reachable from a fresh local profile without a review.
func TestPDFFirstReaderRequiresOnlyLocalSession(t *testing.T) {
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	actor, err := store.LocalActor(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	h := startResearchHTTP(t, store, actor)
	if status, _ := h.request(t, http.MethodGet, "/research/reader", "", nil); status != http.StatusUnauthorized {
		t.Fatalf("unauthenticated reader: got %d, want 401", status)
	}
	h.login(t)
	if status, body := h.request(t, http.MethodGet, "/research/reader", "", nil); status != http.StatusOK {
		t.Fatalf("reader from empty profile: got %d, want 200: %s", status, body)
	}
}

func TestPDFFirstRegionSaveRestartRelocateAndIsolation(t *testing.T) {
	if os.Getenv("SCHOLAR_PDFIUM_DLL") == "" {
		t.Skip("PDFium is not configured")
	}
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "synthetic.pdf")
	if err := os.WriteFile(path, syntheticReaderPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	h := startResearchHTTP(t, store, "reader-a")
	h.login(t)
	headers := map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	post := func(h *researchHTTP, action string, input any, headers map[string]string) (int, []byte) {
		t.Helper()
		b, err := json.Marshal(input)
		if err != nil {
			t.Fatal(err)
		}
		return h.request(t, "POST", "/api/v1/research/reader/"+action, string(b), headers)
	}
	status, body := post(h, "open", map[string]any{"path": path}, headers)
	if status != 200 {
		t.Fatalf("open: %d %s", status, body)
	}
	var opened struct {
		Session string `json:"session"`
		Pages   int    `json:"pages"`
	}
	if json.Unmarshal(body, &opened) != nil || opened.Pages != 1 {
		t.Fatalf("open response: %s", body)
	}
	status, body = h.request(t, "GET", "/api/v1/research/reader/library", "", nil)
	if status != 200 || !bytes.Contains(body, []byte(`"items":[]`)) {
		t.Fatalf("temporary open created evidence: %d %s", status, body)
	}
	status, body = post(h, "render", map[string]any{"session": opened.Session, "page": 1, "width": 900}, headers)
	if status != 200 {
		t.Fatalf("render: %d %s", status, body)
	}
	var rendered struct {
		Frame  string `json:"frame"`
		Width  int    `json:"width"`
		Height int    `json:"height"`
	}
	if json.Unmarshal(body, &rendered) != nil || rendered.Frame == "" {
		t.Fatal("missing frame")
	}
	oldFrame := rendered.Frame
	status, body = post(h, "render", map[string]any{"session": opened.Session, "page": 1, "width": 900}, headers)
	if status != 200 || json.Unmarshal(body, &rendered) != nil {
		t.Fatal("second render failed")
	}
	status, _ = post(h, "save", map[string]any{"session": opened.Session, "frame": oldFrame, "x1": 30, "y1": 30, "x2": 180, "y2": 180}, headers)
	if status != 409 {
		t.Fatalf("stale frame accepted: %d", status)
	}
	selection := map[string]any{"session": opened.Session, "frame": rendered.Frame, "x1": 30, "y1": 30, "x2": 180, "y2": 180, "note": "private synthetic note"}
	status, body = post(h, "save", selection, headers)
	if status != 200 {
		t.Fatalf("save: %d %s", status, body)
	}
	var saved struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(body, &saved) != nil || saved.ID == "" {
		t.Fatal("missing saved ID")
	}
	status, _ = post(h, "save", selection, headers)
	if status != 409 {
		t.Fatalf("saved frame replay accepted: %d", status)
	}
	status, body = post(h, "render", map[string]any{"session": opened.Session, "page": 1, "width": 900, "id": saved.ID}, headers)
	if status != 200 || json.Unmarshal(body, &rendered) != nil {
		t.Fatal("render after save failed")
	}
	status, _ = post(h, "save", map[string]any{"session": opened.Session, "frame": rendered.Frame, "x1": 200, "y1": 200, "x2": 250, "y2": 250}, headers)
	if status != 200 {
		t.Fatalf("second region save: %d", status)
	}
	other := startResearchHTTP(t, store, "reader-b")
	other.login(t)
	otherHeaders := map[string]string{"Origin": other.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": other.csrf(t)}
	status, body = other.request(t, "GET", "/api/v1/research/reader/library", "", nil)
	if status != 200 || !bytes.Contains(body, []byte(`"items":[]`)) {
		t.Fatalf("cross-actor list: %d", status)
	}
	status, _ = post(other, "save", map[string]any{"session": opened.Session, "frame": rendered.Frame, "x1": 30, "y1": 30, "x2": 180, "y2": 180}, otherHeaders)
	if status != 404 {
		t.Fatalf("cross-actor save: %d", status)
	}
	status, _ = post(other, "reopen", map[string]any{"id": saved.ID}, otherHeaders)
	if status != 404 {
		t.Fatalf("cross-actor reopen: %d", status)
	}
	h.close()
	other.close()
	if err := store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h = startResearchHTTP(t, store, "reader-a")
	h.login(t)
	headers = map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	moved := filepath.Join(t.TempDir(), "moved.pdf")
	if err = os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	status, _ = post(h, "reopen", map[string]any{"id": saved.ID}, headers)
	if status == 200 {
		t.Fatal("missing source reopened")
	}
	bad := filepath.Join(t.TempDir(), "changed.pdf")
	if err = os.WriteFile(bad, append(syntheticReaderPDF(), []byte("changed")...), 0600); err != nil {
		t.Fatal(err)
	}
	status, _ = post(h, "reopen", map[string]any{"id": saved.ID, "path": bad}, headers)
	if status == 200 {
		t.Fatal("changed source accepted")
	}
	status, body = post(h, "reopen", map[string]any{"id": saved.ID, "path": moved}, headers)
	if status != 200 {
		t.Fatalf("identical source: %d %s", status, body)
	}
	var reopened struct {
		Session string `json:"session"`
		Page    int    `json:"page"`
		Note    string `json:"note"`
	}
	if json.Unmarshal(body, &reopened) != nil || reopened.Page != 1 || reopened.Note != "private synthetic note" {
		t.Fatalf("reopen response: %s", body)
	}
	status, body = post(h, "render", map[string]any{"session": reopened.Session, "page": 1, "width": 900, "id": saved.ID}, headers)
	if status != 200 || !bytes.Contains(body, []byte(`"selection":[30,30,180,180]`)) {
		t.Fatalf("project: %d %s", status, body[:min(len(body), 300)])
	}
}

func syntheticReaderPDF() []byte { return syntheticReaderPDFWithMedia("0 0 300 300") }

func syntheticReaderPDFWithMedia(media string) []byte {
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R] /Count 1 >>", fmt.Sprintf("<< /Type /Page /Parent 2 0 R /MediaBox [%s] /Contents 4 0 R >>", media), "<< /Length 30 >>\nstream\n0 0 0 rg 30 30 100 100 re f\nendstream"}
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	offsets := []int{0}
	for i, o := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, o)
	}
	xref := b.Len()
	fmt.Fprintf(&b, "xref\n0 %d\n0000000000 65535 f \n", len(offsets))
	for _, o := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", o)
	}
	fmt.Fprintf(&b, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(offsets), xref)
	return b.Bytes()
}

func TestPDFFirstMissingRuntime(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows reader")
	}
	if os.Getenv("NEXUS_TEST_NO_PDFIUM") != "1" {
		cmd := exec.Command(os.Args[0], "-test.run=^TestPDFFirstMissingRuntime$")
		for _, v := range os.Environ() {
			if !strings.HasPrefix(strings.ToUpper(v), "SCHOLAR_PDFIUM_DLL=") && !strings.HasPrefix(strings.ToUpper(v), "NEXUS_TEST_NO_PDFIUM=") {
				cmd.Env = append(cmd.Env, v)
			}
		}
		cmd.Env = append(cmd.Env, "NEXUS_TEST_NO_PDFIUM=1", "SCHOLAR_PDFIUM_DLL="+filepath.Join(t.TempDir(), "missing.dll"))
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("missing runtime subprocess: %v %s", err, output)
		}
		return
	}
	path := filepath.Join(t.TempDir(), "synthetic.pdf")
	if err := os.WriteFile(path, syntheticReaderPDF(), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := startResearchHTTP(t, store, "actor")
	h.login(t)
	b, _ := json.Marshal(map[string]any{"path": path})
	headers := map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	status, body := h.request(t, "POST", "/api/v1/research/reader/open", string(b), headers)
	if status != 503 || !bytes.Contains(body, []byte("SCHOLAR_PDFIUM_DLL")) {
		t.Fatalf("missing runtime response: %d %s", status, body)
	}
	status, _ = h.request(t, "GET", "/api/v1/research/workspaces", "", nil)
	if status != 200 {
		t.Fatalf("unrelated research unavailable: %d", status)
	}
}

func TestPDFFirstTallPageCanReopen(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("SCHOLAR_PDFIUM_DLL") == "" {
		t.Skip("Windows reader with PDFium required")
	}
	path := filepath.Join(t.TempDir(), "tall.pdf")
	if err := os.WriteFile(path, syntheticReaderPDFWithMedia("0 0 100 1500"), 0600); err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	store, err := workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	h := startResearchHTTP(t, store, "reader-a")
	h.login(t)
	headers := map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	post := func(action string, input any) (int, []byte) {
		b, _ := json.Marshal(input)
		return h.request(t, "POST", "/api/v1/research/reader/"+action, string(b), headers)
	}
	status, body := post("open", map[string]any{"path": path})
	if status != 200 {
		t.Fatalf("open: %d %s", status, body)
	}
	var opened struct {
		Session string `json:"session"`
		Width   int    `json:"width"`
	}
	if err = json.Unmarshal(body, &opened); err != nil {
		t.Fatal(err)
	}
	if opened.Width >= 900 || opened.Width < 600 {
		t.Fatalf("unexpected fitted open width: %d", opened.Width)
	}
	status, body = post("render", map[string]any{"session": opened.Session, "page": 1, "width": 900})
	var fitted struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if status != 200 || json.Unmarshal(body, &fitted) != nil || fitted.Height > 10000 || fitted.Width != opened.Width {
		t.Fatalf("fitted render: %d width=%d height=%d", status, fitted.Width, fitted.Height)
	}
	status, body = post("render", map[string]any{"session": opened.Session, "page": 1, "width": 600})
	if status != 200 {
		t.Fatalf("render: %d %s", status, body)
	}
	var frame struct {
		Frame string `json:"frame"`
	}
	if err = json.Unmarshal(body, &frame); err != nil {
		t.Fatal(err)
	}
	status, body = post("save", map[string]any{"session": opened.Session, "frame": frame.Frame, "x1": 10, "y1": 10, "x2": 100, "y2": 100})
	if status != 200 {
		t.Fatalf("save: %d %s", status, body)
	}
	var saved struct {
		ID string `json:"id"`
	}
	if err = json.Unmarshal(body, &saved); err != nil {
		t.Fatal(err)
	}
	h.close()
	if err = store.Close(); err != nil {
		t.Fatal(err)
	}
	store, err = workspace.Open(root)
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h = startResearchHTTP(t, store, "reader-a")
	h.login(t)
	headers = map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	status, body = post("reopen", map[string]any{"id": saved.ID})
	if status != 200 {
		t.Fatalf("reopen tall page: %d %s", status, body)
	}
	var reopened struct {
		Session string `json:"session"`
		Width   int    `json:"width"`
	}
	if json.Unmarshal(body, &reopened) != nil || reopened.Width != opened.Width {
		t.Fatal("wrong reopen width")
	}
	status, body = post("render", map[string]any{"session": reopened.Session, "page": 1, "width": 600, "id": saved.ID})
	if status != 200 || !bytes.Contains(body, []byte(`"selection":[10,10,100,100]`)) {
		t.Fatalf("exact tall-page projection: %d", status)
	}
	status, body = post("render", map[string]any{"session": reopened.Session, "page": 1, "width": 900, "id": saved.ID})
	if status != 200 || !bytes.Contains(body, []byte(`"selection":`)) {
		t.Fatalf("reopen projection: %d", status)
	}
	moved := filepath.Join(t.TempDir(), "moved.pdf")
	if err = os.Rename(path, moved); err != nil {
		t.Fatal(err)
	}
	changed := filepath.Join(t.TempDir(), "changed.pdf")
	if err = os.WriteFile(changed, append(syntheticReaderPDFWithMedia("0 0 100 1500"), []byte("different")...), 0600); err != nil {
		t.Fatal(err)
	}
	status, _ = post("reopen", map[string]any{"id": saved.ID, "path": changed})
	if status == 200 {
		t.Fatal("changed source accepted")
	}
	status, body = post("reopen", map[string]any{"id": saved.ID, "path": moved})
	if status != 200 {
		t.Fatalf("relocate: %d %s", status, body)
	}
}

func TestPDFFirstWidePageUsesRenderableWidth(t *testing.T) {
	if runtime.GOOS != "windows" || os.Getenv("SCHOLAR_PDFIUM_DLL") == "" {
		t.Skip("Windows reader with PDFium required")
	}
	path := filepath.Join(t.TempDir(), "wide.pdf")
	if err := os.WriteFile(path, syntheticReaderPDFWithMedia("0 0 4000 1"), 0600); err != nil {
		t.Fatal(err)
	}
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	h := startResearchHTTP(t, store, "reader-a")
	h.login(t)
	headers := map[string]string{"Origin": h.server.URL, "Content-Type": "application/json", "X-XSRF-TOKEN": h.csrf(t)}
	post := func(action string, input any) (int, []byte) {
		b, _ := json.Marshal(input)
		return h.request(t, "POST", "/api/v1/research/reader/"+action, string(b), headers)
	}
	status, body := post("open", map[string]any{"path": path})
	if status != 200 {
		t.Fatalf("open: %d %s", status, body)
	}
	var opened struct {
		Session string `json:"session"`
		Width   int    `json:"width"`
		Min     int    `json:"min_width"`
		Max     int    `json:"max_width"`
	}
	if json.Unmarshal(body, &opened) != nil || opened.Width < 2000 || opened.Width != opened.Min || opened.Max > 2400 {
		t.Fatalf("invalid fitted width: %s", body)
	}
	status, body = post("render", map[string]any{"session": opened.Session, "page": 1, "width": 900})
	if status != 200 {
		t.Fatalf("render: %d", status)
	}
	var frame struct {
		Width  int `json:"width"`
		Height int `json:"height"`
	}
	if json.Unmarshal(body, &frame) != nil || frame.Width != opened.Width || frame.Height != 1 {
		t.Fatalf("invalid fitted raster: %d x %d", frame.Width, frame.Height)
	}
}
