// Package zitadel est le port vers Zitadel : l'interface Client et son adaptateur HTTP (API v2).
//
// Pourquoi une interface : la synchronisation dépend du contrat, pas du transport ; elle se
// teste avec un faux client, et l'adaptateur se teste seul contre un faux serveur HTTP.
package zitadel

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"
)

// Organization est une organisation telle que lue dans Zitadel.
type Organization struct {
	ID     string
	Name   string
	Active bool
}

// Client lit les organisations de Zitadel.
type Client interface {
	ListOrganizations(ctx context.Context) ([]Organization, error)
}

// HTTPClient implémente Client avec l'API v2 de Zitadel.
type HTTPClient struct {
	// BaseURL est l'adresse de Zitadel, par exemple http://zitadel.zitadel.svc:8080.
	BaseURL string
	// Host, s'il est renseigné, remplace l'en-tête Host : Zitadel identifie son instance par
	// le domaine externe, même appelé par son adresse interne au cluster.
	Host string
	// TokenFile contient le jeton d'accès. Relu à chaque appel : une rotation du secret
	// monté est prise en compte sans redémarrage.
	TokenFile string
	// PageSize est le nombre d'organisations par page.
	PageSize int
	// HTTP est le client HTTP utilisé (délai d'expiration obligatoire).
	HTTP *http.Client
}

// NewHTTPClient crée un adaptateur avec des valeurs sûres (délai de 15 s, pages de 100).
func NewHTTPClient(baseURL, host, tokenFile string) *HTTPClient {
	return &HTTPClient{
		BaseURL:   strings.TrimRight(baseURL, "/"),
		Host:      host,
		TokenFile: tokenFile,
		PageSize:  100,
		HTTP:      &http.Client{Timeout: 15 * time.Second},
	}
}

type searchRequest struct {
	Query struct {
		Offset string `json:"offset"`
		Limit  int    `json:"limit"`
		Asc    bool   `json:"asc"`
	} `json:"query"`
}

type searchResponse struct {
	Details struct {
		TotalResult string `json:"totalResult"`
	} `json:"details"`
	Result []struct {
		ID    string `json:"id"`
		Name  string `json:"name"`
		State string `json:"state"`
	} `json:"result"`
}

// ListOrganizations renvoie toutes les organisations, page par page.
func (c *HTTPClient) ListOrganizations(ctx context.Context) ([]Organization, error) {
	var out []Organization
	for offset := 0; ; offset += c.PageSize {
		page, total, err := c.searchPage(ctx, offset)
		if err != nil {
			return nil, err
		}
		out = append(out, page...)
		if len(page) < c.PageSize || len(out) >= total {
			return out, nil
		}
	}
}

func (c *HTTPClient) searchPage(ctx context.Context, offset int) ([]Organization, int, error) {
	token, err := os.ReadFile(c.TokenFile)
	if err != nil {
		return nil, 0, fmt.Errorf("lecture du jeton : %w", err)
	}
	var body searchRequest
	body.Query.Offset = strconv.Itoa(offset)
	body.Query.Limit = c.PageSize
	body.Query.Asc = true
	payload, _ := json.Marshal(body)

	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v2/organizations/_search", bytes.NewReader(payload))
	if err != nil {
		return nil, 0, err
	}
	req.Header.Set("Authorization", "Bearer "+strings.TrimSpace(string(token)))
	req.Header.Set("Content-Type", "application/json")
	if c.Host != "" {
		req.Host = c.Host
	}

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, 0, fmt.Errorf("appel Zitadel : %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, 0, fmt.Errorf("Zitadel a répondu %d : %.200s", resp.StatusCode, raw)
	}

	var parsed searchResponse
	if err := json.Unmarshal(raw, &parsed); err != nil {
		return nil, 0, fmt.Errorf("réponse Zitadel illisible : %w", err)
	}
	total, err := strconv.Atoi(parsed.Details.TotalResult)
	if err != nil {
		return nil, 0, fmt.Errorf("total illisible %q : %w", parsed.Details.TotalResult, err)
	}
	orgs := make([]Organization, 0, len(parsed.Result))
	for _, r := range parsed.Result {
		orgs = append(orgs, Organization{ID: r.ID, Name: r.Name, Active: r.State == "ORGANIZATION_STATE_ACTIVE"})
	}
	return orgs, total, nil
}
