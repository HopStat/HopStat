package turnstile

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
)

func TestHostnamesAreCaseInsensitive(t *testing.T) {
	if got := ParseHostnames("LG.Example lg.example"); len(got) != 1 || got[0] != "lg.example" {
		t.Fatalf("ParseHostnames = %v", got)
	}
	v := New(Config{Secret: "s", Hostnames: []string{"LG.Example"}})
	v.UseHTTPClient(&http.Client{Transport: roundTripFunc(func(*http.Request) (*http.Response, error) {
		body := `{"success":true,"action":"query","hostname":"lg.example"}`
		return &http.Response{StatusCode: http.StatusOK, Body: io.NopCloser(strings.NewReader(body))}, nil
	})})
	if err := v.Verify(context.Background(), "token", ""); err != nil {
		t.Fatal(err)
	}
}
