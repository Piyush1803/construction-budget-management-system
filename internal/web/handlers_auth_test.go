package web

import "testing"

func TestSafeNext(t *testing.T) {
	tests := map[string]string{
		"":                     "",
		"/projects":            "/projects",
		"/projects/x?tab=boq":  "/projects/x?tab=boq",
		"//evil.example":       "",
		"/\\evil.example":      "",
		"https://evil.example": "",
		"projects":             "",
		"/a\r\nSet-Cookie: x":  "",
	}
	for in, want := range tests {
		if got := safeNext(in); got != want {
			t.Errorf("safeNext(%q) = %q, want %q", in, got, want)
		}
	}
}
