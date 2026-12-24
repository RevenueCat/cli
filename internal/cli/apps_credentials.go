package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

type appStoreFlag struct {
	name, usage string
	types       []string
	// Secrets are read from a file so they stay out of shell history and process lists.
	fromFile bool
}

var appStoreFlags = []appStoreFlag{
	{name: "shared-secret-file", usage: "App Store, Mac App Store or Amazon shared secret", types: []string{"app_store", "mac_app_store", "amazon"}, fromFile: true},
	{name: "subscription-private-key-file", usage: "App Store In-App Purchase key (.p8)", types: []string{"app_store"}, fromFile: true},
	{name: "subscription-key-id", usage: "In-App Purchase key ID", types: []string{"app_store"}},
	{name: "subscription-key-issuer", usage: "In-App Purchase key issuer ID", types: []string{"app_store"}},
	{name: "copy-subscription-key-from", usage: "ID of an App Store app in this project to copy the In-App Purchase key from", types: []string{"app_store"}},
	{name: "app-store-connect-api-key-file", usage: "App Store Connect API key (.p8)", types: []string{"app_store"}, fromFile: true},
	{name: "app-store-connect-api-key-id", usage: "App Store Connect API key ID", types: []string{"app_store"}},
	{name: "app-store-connect-api-key-issuer", usage: "App Store Connect API key issuer ID", types: []string{"app_store"}},
	{name: "copy-app-store-connect-api-key-from", usage: "ID of an App Store app in this project to copy the App Store Connect API key from", types: []string{"app_store"}},
	{name: "app-store-connect-vendor-number", usage: "App Store Connect vendor number", types: []string{"app_store"}},
	{name: "play-service-account-file", usage: "Google Play service account key (JSON)", types: []string{"play_store"}, fromFile: true},
	{name: "roku-api-key-file", usage: "Roku Pay API key", types: []string{"roku"}, fromFile: true},
	{name: "roku-channel-id", usage: "Roku channel ID", types: []string{"roku"}},
	{name: "roku-channel-name", usage: "Roku channel name", types: []string{"roku"}},
	{name: "paddle-api-key-file", usage: "Paddle server-side API key", types: []string{"paddle"}, fromFile: true},
}

func addAppStoreFlags(cmd *cobra.Command) {
	for _, f := range appStoreFlags {
		usage := f.usage
		if f.fromFile {
			usage += ", from a file or - for stdin"
		}
		cmd.Flags().String(f.name, "", usage)
	}
	cmd.MarkFlagsMutuallyExclusive("subscription-private-key-file", "copy-subscription-key-from")
	cmd.MarkFlagsMutuallyExclusive("app-store-connect-api-key-file", "copy-app-store-connect-api-key-from")
}

func readAppStoreFlags(cmd *cobra.Command) (map[string]*string, error) {
	var stdinFlags []string
	for _, f := range appStoreFlags {
		if f.fromFile && cmd.Flags().Lookup(f.name).Value.String() == "-" {
			stdinFlags = append(stdinFlags, "--"+f.name)
		}
	}
	if len(stdinFlags) > 1 {
		return nil, usageError{fmt.Errorf("only one of %s can read from stdin", strings.Join(stdinFlags, ", "))}
	}
	values := map[string]*string{}
	for _, f := range appStoreFlags {
		if !cmd.Flags().Changed(f.name) {
			continue
		}
		value := cmd.Flags().Lookup(f.name).Value.String()
		if value == "" {
			return nil, usageError{fmt.Errorf("--%s can't be empty", f.name)}
		}
		if f.fromFile {
			data, err := readConfigBytes(value, maxConfigBytes)
			if err != nil {
				return nil, usageError{fmt.Errorf("--%s: %w", f.name, err)}
			}
			value = strings.TrimSpace(string(data))
			if value == "" {
				return nil, usageError{fmt.Errorf("--%s: the file is empty", f.name)}
			}
		}
		values[f.name] = &value
	}
	// The API would otherwise keep the old ID next to the new key.
	for file, id := range map[string]string{
		"subscription-private-key-file":  "subscription-key-id",
		"app-store-connect-api-key-file": "app-store-connect-api-key-id",
	} {
		if values[file] != nil && values[id] == nil {
			return nil, usageError{fmt.Errorf("--%s needs --%s, the ID of the new key", file, id)}
		}
	}
	return values, nil
}

func applyAppStoreValues(input *api.UpdateAppRequest, appType string, values map[string]*string) error {
	for _, f := range appStoreFlags {
		if values[f.name] != nil && !slices.Contains(f.types, appType) {
			return usageError{fmt.Errorf("--%s only works on %s apps; this app is %s", f.name, strings.Join(f.types, ", "), appType)}
		}
	}
	switch appType {
	case "amazon":
		input.Amazon = &api.UpdateAppRequestAmazon{SharedSecret: values["shared-secret-file"]}
	case "app_store":
		input.AppStore = &api.UpdateAppRequestAppStore{
			SharedSecret:                       values["shared-secret-file"],
			SubscriptionPrivateKey:             values["subscription-private-key-file"],
			SubscriptionKeyID:                  values["subscription-key-id"],
			SubscriptionKeyIssuer:              values["subscription-key-issuer"],
			CopySubscriptionKeyFromAppID:       values["copy-subscription-key-from"],
			AppStoreConnectAPIKey:              values["app-store-connect-api-key-file"],
			AppStoreConnectAPIKeyID:            values["app-store-connect-api-key-id"],
			AppStoreConnectAPIKeyIssuer:        values["app-store-connect-api-key-issuer"],
			CopyAppStoreConnectAPIKeyFromAppID: values["copy-app-store-connect-api-key-from"],
			AppStoreConnectVendorNumber:        values["app-store-connect-vendor-number"],
		}
	case "mac_app_store":
		input.MacAppStore = &api.UpdateAppRequestMacAppStore{SharedSecret: values["shared-secret-file"]}
	case "paddle":
		input.Paddle = &api.UpdateAppRequestPaddle{PaddleAPIKey: values["paddle-api-key-file"]}
	case "play_store":
		input.PlayStore = &api.UpdateAppRequestPlayStore{PlayServiceAccountCredentialsJSON: values["play-service-account-file"]}
	case "roku":
		input.Roku = &api.UpdateAppRequestRoku{
			RokuAPIKey:      values["roku-api-key-file"],
			RokuChannelID:   values["roku-channel-id"],
			RokuChannelName: values["roku-channel-name"],
		}
	}
	return nil
}

// The API saves a first key without its issuer, but can't use it.
func requireAppleKeyIssuer(app *api.App, values map[string]*string) error {
	if app.AppStore == nil {
		return nil
	}
	for _, key := range []struct {
		file, issuer string
		configured   bool
	}{
		{"subscription-private-key-file", "subscription-key-issuer", app.AppStore.SubscriptionKeyConfigured},
		{"app-store-connect-api-key-file", "app-store-connect-api-key-issuer", app.AppStore.AppStoreConnectAPIKeyConfigured},
	} {
		if values[key.file] != nil && values[key.issuer] == nil && !key.configured {
			return usageError{fmt.Errorf("--%s needs --%s, as this app has no working key yet", key.file, key.issuer)}
		}
	}
	return nil
}
