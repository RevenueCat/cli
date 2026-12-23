package cli

import (
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

const maxCredentialBytes = 1 << 20

type appStoreFlag struct {
	name, usage string
	types       []string
	// Secrets are read from a file so they stay out of shell history and process lists.
	fromFile bool
	set      func(*api.UpdateAppRequest, string)
}

var appStoreFlags = []appStoreFlag{
	{name: "shared-secret-file", usage: "App Store, Mac App Store or Amazon shared secret", types: []string{"app_store", "mac_app_store", "amazon"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) {
			switch {
			case r.AppStore != nil:
				r.AppStore.SharedSecret = &v
			case r.MacAppStore != nil:
				r.MacAppStore.SharedSecret = &v
			case r.Amazon != nil:
				r.Amazon.SharedSecret = &v
			}
		}},
	{name: "subscription-private-key-file", usage: "App Store In-App Purchase key (.p8)", types: []string{"app_store"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.SubscriptionPrivateKey = &v }},
	{name: "subscription-key-id", usage: "In-App Purchase key ID", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.SubscriptionKeyID = &v }},
	{name: "subscription-key-issuer", usage: "In-App Purchase key issuer ID", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.SubscriptionKeyIssuer = &v }},
	{name: "copy-subscription-key-from", usage: "ID of an App Store app in this project to copy the In-App Purchase key from", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.CopySubscriptionKeyFromAppID = &v }},
	{name: "app-store-connect-api-key-file", usage: "App Store Connect API key (.p8)", types: []string{"app_store"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.AppStoreConnectAPIKey = &v }},
	{name: "app-store-connect-api-key-id", usage: "App Store Connect API key ID", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.AppStoreConnectAPIKeyID = &v }},
	{name: "app-store-connect-api-key-issuer", usage: "App Store Connect API key issuer ID", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.AppStoreConnectAPIKeyIssuer = &v }},
	{name: "copy-app-store-connect-api-key-from", usage: "ID of an App Store app in this project to copy the App Store Connect API key from", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.CopyAppStoreConnectAPIKeyFromAppID = &v }},
	{name: "app-store-connect-vendor-number", usage: "App Store Connect vendor number", types: []string{"app_store"},
		set: func(r *api.UpdateAppRequest, v string) { r.AppStore.AppStoreConnectVendorNumber = &v }},
	{name: "play-service-account-file", usage: "Google Play service account key (JSON)", types: []string{"play_store"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) { r.PlayStore.PlayServiceAccountCredentialsJSON = &v }},
	{name: "roku-api-key-file", usage: "Roku Pay API key", types: []string{"roku"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) { r.Roku.RokuAPIKey = &v }},
	{name: "roku-channel-id", usage: "Roku channel ID", types: []string{"roku"},
		set: func(r *api.UpdateAppRequest, v string) { r.Roku.RokuChannelID = &v }},
	{name: "roku-channel-name", usage: "Roku channel name", types: []string{"roku"},
		set: func(r *api.UpdateAppRequest, v string) { r.Roku.RokuChannelName = &v }},
	{name: "paddle-api-key-file", usage: "Paddle server-side API key", types: []string{"paddle"}, fromFile: true,
		set: func(r *api.UpdateAppRequest, v string) { r.Paddle.PaddleAPIKey = &v }},
}

type appStoreValue struct {
	flag  appStoreFlag
	value string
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

func readAppStoreFlags(cmd *cobra.Command) ([]appStoreValue, error) {
	var stdinFlags []string
	for _, f := range appStoreFlags {
		if f.fromFile && cmd.Flags().Lookup(f.name).Value.String() == "-" {
			stdinFlags = append(stdinFlags, "--"+f.name)
		}
	}
	if len(stdinFlags) > 1 {
		return nil, usageError{fmt.Errorf("only one of %s can read from stdin", strings.Join(stdinFlags, ", "))}
	}
	var values []appStoreValue
	for _, f := range appStoreFlags {
		if !cmd.Flags().Changed(f.name) {
			continue
		}
		value, err := cmd.Flags().GetString(f.name)
		if err != nil {
			return nil, err
		}
		if value == "" {
			return nil, usageError{fmt.Errorf("--%s can't be empty", f.name)}
		}
		if f.fromFile {
			data, err := readConfigBytes(value, maxCredentialBytes)
			if err != nil {
				return nil, usageError{fmt.Errorf("--%s: %w", f.name, err)}
			}
			value = strings.TrimSpace(string(data))
			if value == "" {
				return nil, usageError{fmt.Errorf("--%s: the file is empty", f.name)}
			}
		}
		values = append(values, appStoreValue{f, value})
	}
	return values, nil
}

func applyAppStoreValues(input *api.UpdateAppRequest, appType string, values []appStoreValue) error {
	for _, v := range values {
		if !slices.Contains(v.flag.types, appType) {
			return usageError{fmt.Errorf("--%s only works on %s apps; this app is %s", v.flag.name, strings.Join(v.flag.types, ", "), appType)}
		}
	}
	switch appType {
	case "amazon":
		input.Amazon = &api.UpdateAppRequestAmazon{}
	case "app_store":
		input.AppStore = &api.UpdateAppRequestAppStore{}
	case "mac_app_store":
		input.MacAppStore = &api.UpdateAppRequestMacAppStore{}
	case "paddle":
		input.Paddle = &api.UpdateAppRequestPaddle{}
	case "play_store":
		input.PlayStore = &api.UpdateAppRequestPlayStore{}
	case "roku":
		input.Roku = &api.UpdateAppRequestRoku{}
	}
	for _, v := range values {
		v.flag.set(input, v.value)
	}
	return nil
}
