package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/pocketbase/pocketbase/tools/router"
)

func TestDecodePocketBaseBody(t *testing.T) {
	for _, tc := range []struct {
		raw   string
		valid bool
	}{{"{}", true}, {"{} {}", false}, {"", false}, {"{", false}} {
		r := httptest.NewRequest("POST", "/test", strings.NewReader(tc.raw))
		r.Body = &router.RereadableReadCloser{ReadCloser: r.Body}
		defer r.Body.Close()
		var dst map[string]any
		if err := decode(r, &dst); (err == nil) != tc.valid {
			t.Errorf("%q: %v", tc.raw, err)
		}
	}
}
