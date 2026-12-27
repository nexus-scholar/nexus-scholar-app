package researchworkspaces_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"app/bootstrap"
	"app/internal/ai"
	"app/internal/localauth"
	"app/internal/workspace"
	laravel "go.laravel.com"
	"go.laravel.com/config"
)

func TestDuplicateBatchEndpointsRequireSession(t *testing.T) {
	store, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	server := httptest.NewUnstartedServer(nil)
	boundary, err := localauth.New(server.Listener.Addr().String(), "test-actor")
	if err != nil {
		t.Fatal(err)
	}
	opts := bootstrap.ResearchOptions(boundary, store, ai.NewGateway(ai.GatewayConfig{Connections: store}))
	opts.Env = config.NewEnv(map[string]string{"APP_ENV": "testing", "DATABASE_URL": "sqlite::memory:", "CACHE_STORE": "memory", "QUEUE_CONNECTION": "sync", "OTEL_SDK_DISABLED": "true", "INERTIA_SSR": "false"})
	app, err := laravel.New(opts)
	if err != nil {
		t.Fatal(err)
	}
	defer app.Close()
	server.Config.Handler = app
	server.Start()
	defer server.Close()
	base := server.URL + "/api/v1/research/workspaces/w/reviews/r/corpus/duplicate-batches"
	for _, tc := range []struct{ method, suffix string }{{"GET", "/preview"}, {"GET", ""}, {"POST", ""}, {"POST", "/b/undo"}} {
		t.Run(tc.method+tc.suffix, func(t *testing.T) {
			req, err := http.NewRequest(tc.method, base+tc.suffix, nil)
			if err != nil {
				t.Fatal(err)
			}
			res, err := server.Client().Do(req)
			if err != nil {
				t.Fatal(err)
			}
			defer res.Body.Close()
			if res.StatusCode != http.StatusUnauthorized && !(tc.method == "POST" && res.StatusCode == 419) {
				t.Fatalf("guest status = %d", res.StatusCode)
			}
		})
	}
}
