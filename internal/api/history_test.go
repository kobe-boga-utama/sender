package api

import "testing"

func TestListMessagesParams(t *testing.T) {
	srv, _, key := fileServer(t)
	for path, want := range map[string]int{
		"/api/v1/messages": 200,
		"/api/v1/messages?status=completed,partial&from=2026-12-01&to=2026-12-10": 200,
		"/api/v1/messages?from=2026-12-01T00:00:00%2B07:00":                       200,
		"/api/v1/messages?status=selesai":                                         400,
		"/api/v1/messages?from=kemarin":                                           400,
		"/api/v1/messages?from=2026-12-10&to=2026-12-01":                          400,
	} {
		c, m := req2(t, srv, key, "GET", path, nil, nil)
		if c != want {
			t.Errorf("%s: %d %v", path, c, m)
		}
		if c == 200 && (m["limit"].(float64) != 25 || m["status_counts"] == nil) {
			t.Errorf("%s: %v", path, m)
		}
	}
}
