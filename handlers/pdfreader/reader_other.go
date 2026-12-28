//go:build !windows

package pdfreader

import (
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

type security interface {
	Handle(*web.Request, web.Next) *web.Response
}

func Register(r *routing.Router, b security, _ any) {
	r.Get("/research/reader", func(req *web.Request) *web.Response {
		return b.Handle(req, func(*web.Request) *web.Response { return web.Text("The local PDF reader is available on Windows.") })
	})
}
