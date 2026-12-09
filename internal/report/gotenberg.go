// Package report turns pages into files: PDF through Gotenberg (Chromium)
// and Excel workbooks.
package report

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"strings"
	"time"
)

// Asset is a file the HTML refers to by name, such as "charts.js".
type Asset struct {
	Name string
	Data []byte
}

// Gotenberg converts HTML to PDF with Gotenberg's Chromium route.
type Gotenberg struct {
	URL    string // e.g. http://gotenberg:3000
	Client *http.Client
}

// ErrNotConfigured is returned when no Gotenberg URL is set.
var ErrNotConfigured = errors.New("PDF service not configured (set GOTENBERG_URL)")

// PDF renders index.html and its assets to an A4 PDF. Chromium waits until
// waitFor (a JavaScript expression) is true, e.g. until the charts are drawn.
func (g Gotenberg) PDF(ctx context.Context, html []byte, assets []Asset, waitFor string) ([]byte, error) {
	if g.URL == "" {
		return nil, ErrNotConfigured
	}
	var body bytes.Buffer
	mw := multipart.NewWriter(&body)
	files := append([]Asset{{Name: "index.html", Data: html}}, assets...)
	for _, f := range files {
		w, err := mw.CreateFormFile("files", f.Name)
		if err != nil {
			return nil, err
		}
		if _, err := w.Write(f.Data); err != nil {
			return nil, err
		}
	}
	fields := map[string]string{
		"paperWidth": "210mm", "paperHeight": "297mm",
		"marginTop": "12mm", "marginBottom": "12mm", "marginLeft": "10mm", "marginRight": "10mm",
		"printBackground": "true",
	}
	if waitFor != "" {
		fields["waitForExpression"] = waitFor
	}
	for k, v := range fields {
		if err := mw.WriteField(k, v); err != nil {
			return nil, err
		}
	}
	if err := mw.Close(); err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(g.URL, "/")+"/forms/chromium/convert/html", &body)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", mw.FormDataContentType())
	c := g.Client
	if c == nil {
		c = &http.Client{Timeout: 30 * time.Second}
	}
	res, err := c.Do(req)
	if err != nil {
		return nil, fmt.Errorf("gotenberg: %w", err)
	}
	defer res.Body.Close()
	out, err := io.ReadAll(io.LimitReader(res.Body, 50<<20))
	if err != nil {
		return nil, err
	}
	if res.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("gotenberg: status %d: %s", res.StatusCode, bytes.TrimSpace(out[:min(len(out), 300)]))
	}
	if !bytes.HasPrefix(out, []byte("%PDF-")) {
		return nil, errors.New("gotenberg: the answer is not a PDF")
	}
	return out, nil
}
