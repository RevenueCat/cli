package cli_test

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestOfferingMetadata(t *testing.T) {
	const data = `{"nested":{"id":9007199254740993,"show":true}}`
	for _, tc := range []struct {
		name, path, metadata string
		args                 []string
	}{
		{"create", "/projects/proj/offerings", data, []string{"create", "--lookup-key", "pro", "--display-name", "Pro"}},
		{"replace", "/projects/proj/offerings/ofrng_x", data, []string{"update", "ofrng_x"}},
		{"clear", "/projects/proj/offerings/ofrng_x", "{}", []string{"update", "ofrng_x"}},
		{"preserve", "/projects/proj/offerings/ofrng_x", "", []string{"update", "ofrng_x", "--display-name", "New"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var body map[string]json.RawMessage
				if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
					t.Error(err)
				}
				if r.Method != http.MethodPost || r.URL.Path != tc.path || string(body["metadata"]) != tc.metadata {
					t.Errorf("got %s %s, metadata %s", r.Method, r.URL.Path, body["metadata"])
				}
				if tc.metadata == data {
					io.WriteString(w, `{"object":"offering","id":"ofrng_x","metadata":`+data+`}`)
				} else {
					io.WriteString(w, `{"object":"offering","id":"ofrng_x"}`)
				}
			}))
			defer srv.Close()
			args := append([]string{"offerings", "--json", "--no-input"}, tc.args...)
			if tc.metadata != "" {
				args = append(args, "--metadata-file", writeMetadata(t, tc.metadata))
			}
			out, _, err := runProjectSetupCommand(t, srv.URL, args...)
			if err != nil {
				t.Fatal(err)
			}
			if tc.metadata == data && !strings.Contains(out, "9007199254740993") {
				t.Fatalf("rounded metadata in response: %s", out)
			}
		})
	}
}

func writeMetadata(t *testing.T, data string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "metadata.json")
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestRejectInvalidOfferingMetadata(t *testing.T) {
	for _, data := range []string{"", "null", "[]", "{} {}", "{"} {
		path := ""
		if data != "" {
			path = writeMetadata(t, data)
		}
		_, _, err := runProjectSetupCommand(t, "http://127.0.0.1:1", "offerings", "update", "ofrng_x", "--metadata-file", path)
		if err == nil || !strings.Contains(err.Error(), "--metadata-file") {
			t.Errorf("%q: got %v", data, err)
		}
	}
}
