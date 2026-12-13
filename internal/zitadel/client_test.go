package zitadel

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"testing"
)

// fakeZitadel reproduit le format réel de /v2/organizations/_search (observé sur Zitadel v4).
func fakeZitadel(t *testing.T, total int, wantToken string) *httptest.Server {
	t.Helper()
	return httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v2/organizations/_search" || r.Method != http.MethodPost {
			http.NotFound(w, r)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+wantToken {
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprint(w, `{"message":"jeton invalide"}`)
			return
		}
		var req searchRequest
		_ = json.NewDecoder(r.Body).Decode(&req)
		offset, _ := strconv.Atoi(req.Query.Offset)
		type item struct {
			ID    string `json:"id"`
			Name  string `json:"name"`
			State string `json:"state"`
		}
		var result []item
		for i := offset; i < total && i < offset+req.Query.Limit; i++ {
			state := "ORGANIZATION_STATE_ACTIVE"
			if i == 1 {
				state = "ORGANIZATION_STATE_INACTIVE"
			}
			result = append(result, item{ID: strconv.Itoa(1000 + i), Name: fmt.Sprintf("Org %d", i), State: state})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"details": map[string]string{"totalResult": strconv.Itoa(total)},
			"result":  result,
		})
	}))
}

func tokenFile(t *testing.T, token string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "pat")
	if err := os.WriteFile(p, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestListOrganizationsParcourtToutesLesPages(t *testing.T) {
	srv := fakeZitadel(t, 5, "secret")
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "", tokenFile(t, "secret"))
	c.PageSize = 2

	orgs, err := c.ListOrganizations(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(orgs) != 5 {
		t.Fatalf("%d organisations, attendu 5 sur 3 pages", len(orgs))
	}
	if orgs[0].ID != "1000" || !orgs[0].Active || orgs[1].Active {
		t.Fatalf("champs mal lus : %+v", orgs[:2])
	}
}

func TestListOrganizationsRemonteLErreurHTTP(t *testing.T) {
	srv := fakeZitadel(t, 1, "secret")
	defer srv.Close()
	c := NewHTTPClient(srv.URL, "", tokenFile(t, "mauvais"))
	if _, err := c.ListOrganizations(context.Background()); err == nil {
		t.Fatal("un jeton refusé doit produire une erreur")
	}
}

func TestListOrganizationsSansFichierDeJeton(t *testing.T) {
	c := NewHTTPClient("http://127.0.0.1:1", "", filepath.Join(t.TempDir(), "absent"))
	if _, err := c.ListOrganizations(context.Background()); err == nil {
		t.Fatal("un jeton absent doit produire une erreur")
	}
}
