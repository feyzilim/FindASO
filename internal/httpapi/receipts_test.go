package httpapi

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"findaso/internal/search"
)

func TestSearchReceiptsHTTP(t *testing.T) {
	p := routeDatabase(t)
	s, err := search.New(p, routeFixture{})
	if err != nil {
		t.Fatal(err)
	}
	h := New(p, s, nil)
	const id = "12cda675-7845-4d33-9f77-e6bc76ab3104"
	const body = `{"term":"Notas","country":"BR","locale":"pt-BR","lookup":true}`
	get := func(found bool) {
		t.Helper()
		w := routeCall(h, "GET", "/search-receipts/"+id, "")
		var got search.Receipt
		if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &got) != nil || got.Found != found || (found && (got.Term != "notas" || got.RunID <= 0 || !got.Lookup || got.Locale != "pt-BR" || got.Country != "BR")) {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	post := func(want int, body string, ids ...string) string {
		t.Helper()
		r := httptest.NewRequest("POST", "/api/v1/searches", strings.NewReader(body))
		r.Host = "localhost:8080"
		r.Header.Set("Content-Type", "application/json")
		r.Header.Set("X-FindASO", "1")
		for _, id := range ids {
			r.Header.Add("Idempotency-Key", id)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != want {
			t.Fatal(w.Code, w.Body.String())
		}
		return w.Body.String()
	}
	get(false)
	post(400, body, "")
	post(400, body, id, id)
	post(400, body, "bad")
	post(400, `{"term":"notes","country":"US","every_hours":24}`, id)
	get(false)
	first := post(200, body, id)
	get(true)
	if post(200, body, strings.ToUpper(id)) != first {
		t.Fatal("changed receipt")
	}
	post(409, `{"term":"other","country":"BR"}`, id)
	if w := routeCall(h, "GET", "/search-receipts/not-a-uuid", ""); w.Code != 400 {
		t.Fatal(w.Code)
	}
}
