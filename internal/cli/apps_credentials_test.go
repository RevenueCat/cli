package cli_test

import (
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAppsUpdateStoreCredentials(t *testing.T) {
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("s3cret\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		appType, flags, body, wantErr string
	}{
		{"app_store", "--subscription-private-key-file FILE --subscription-key-id K1 --subscription-key-issuer I1",
			`{"app_store":{"subscription_key_id":"K1","subscription_key_issuer":"I1","subscription_private_key":"s3cret"}}`, ""},
		{"app_store", "--app-store-connect-api-key-file FILE --app-store-connect-api-key-id K2 --app-store-connect-api-key-issuer I2 --app-store-connect-vendor-number 123",
			`{"app_store":{"app_store_connect_api_key":"s3cret","app_store_connect_api_key_id":"K2","app_store_connect_api_key_issuer":"I2","app_store_connect_vendor_number":"123"}}`, ""},
		{"app_store", "--copy-subscription-key-from app_2 --copy-app-store-connect-api-key-from app_2",
			`{"app_store":{"copy_app_store_connect_api_key_from_app_id":"app_2","copy_subscription_key_from_app_id":"app_2"}}`, ""},
		{"app_store", "--name New --shared-secret-file FILE", `{"app_store":{"shared_secret":"s3cret"},"name":"New"}`, ""},
		{"mac_app_store", "--shared-secret-file FILE", `{"mac_app_store":{"shared_secret":"s3cret"}}`, ""},
		{"amazon", "--shared-secret-file FILE", `{"amazon":{"shared_secret":"s3cret"}}`, ""},
		{"play_store", "--play-service-account-file FILE", `{"play_store":{"play_service_account_credentials_json":"s3cret"}}`, ""},
		{"roku", "--roku-api-key-file FILE --roku-channel-id C1 --roku-channel-name Chan", `{"roku":{"roku_api_key":"s3cret","roku_channel_id":"C1","roku_channel_name":"Chan"}}`, ""},
		{"paddle", "--paddle-api-key-file FILE", `{"paddle":{"paddle_api_key":"s3cret"}}`, ""},
		{"play_store", "--shared-secret-file FILE", "", "--shared-secret-file only works on app_store, mac_app_store, amazon apps; this app is play_store"},
		{"app_store", "--subscription-private-key-file FILE", "", "--subscription-private-key-file needs --subscription-key-id"},
		{"app_store", "--app-store-connect-api-key-file FILE", "", "--app-store-connect-api-key-file needs --app-store-connect-api-key-id"},
		{"app_store", "--subscription-private-key-file FILE --subscription-key-id K1", "", "--subscription-private-key-file needs --subscription-key-issuer"},
		{"app_store", "--app-store-connect-api-key-file FILE --app-store-connect-api-key-id K2", "", "--app-store-connect-api-key-file needs --app-store-connect-api-key-issuer"},
		{"app_store", "--shared-secret-file /does/not/exist", "", "--shared-secret-file: open /does/not/exist"},
		{"app_store", "--shared-secret-file /dev/null", "", "the file is empty"},
		{"app_store", "--shared-secret-file - --subscription-private-key-file -", "", "can read from stdin"},
	} {
		t.Run(tc.appType+" "+tc.flags, func(t *testing.T) {
			var sent string
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodPost {
					b, _ := io.ReadAll(r.Body)
					sent = strings.TrimSpace(string(b))
				}
				_, _ = io.WriteString(w, `{"id":"app_1","name":"Demo","type":"`+tc.appType+`","app_store":{"subscription_key_configured":false,"app_store_connect_api_key_configured":false}}`)
			}))
			defer srv.Close()
			args := append([]string{"apps", "update", "app_1", "--no-input", "--yes"}, strings.Fields(strings.ReplaceAll(tc.flags, "FILE", secret))...)
			out, stderr, err := runProjectSetupCommand(t, srv.URL, args...)
			if tc.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
					t.Fatalf("got %v, want %s", err, tc.wantErr)
				}
			} else if err != nil {
				t.Fatal(err)
			}
			if sent != tc.body {
				t.Fatalf("sent %s, want %s", sent, tc.body)
			}
			if strings.Contains(out+stderr, "s3cret") {
				t.Fatalf("secret printed: %s %s", out, stderr)
			}
		})
	}
}

func TestAppsUpdateReplacesWorkingAppleKeyWithoutIssuer(t *testing.T) {
	key := filepath.Join(t.TempDir(), "key.p8")
	if err := os.WriteFile(key, []byte("s3cret"), 0o600); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"id":"app_1","name":"Demo","type":"app_store","app_store":{"subscription_key_configured":true,"app_store_connect_api_key_configured":true}}`)
	}))
	defer srv.Close()
	if _, _, err := runProjectSetupCommand(t, srv.URL, "apps", "update", "app_1", "--no-input", "--yes",
		"--subscription-private-key-file", key, "--subscription-key-id", "K1",
		"--app-store-connect-api-key-file", key, "--app-store-connect-api-key-id", "K2"); err != nil {
		t.Fatal(err)
	}
}
