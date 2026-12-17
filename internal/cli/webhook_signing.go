package cli

import (
	"fmt"
	"os"
	"strings"

	"github.com/spf13/cobra"
)

func newWebhookSigningCmd() *cobra.Command {
	cmd := &cobra.Command{Use: "signing", Short: "Manage webhook signing", Annotations: map[string]string{annotationSurface: surfaceExperimental}}
	var path string
	rotate := &cobra.Command{
		Use: "rotate <webhook-id>", Short: "Enable signing or replace the current signing secret",
		Long:    "The previous secret stops working immediately. Save the new secret to a new private file outside your repository. The secret is never printed and cannot be retrieved later.",
		Example: "  rc webhooks signing rotate wh_abc --secret-out ~/.config/webhook-secret --yes",
		Args:    cobra.ExactArgs(1), Annotations: requiresConfirmation(),
		RunE: func(cmd *cobra.Command, args []string) error {
			if strings.TrimSpace(path) == "" || path == "-" {
				return usageError{fmt.Errorf("--secret-out requires a new file path")}
			}
			rt := RuntimeFrom(cmd.Context())
			project, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id := args[0]
			if err := confirmOrAbort(rt, fmt.Sprintf("Rotate the signing secret for webhook %q in project %q? The old secret stops working immediately.", id, project)); err != nil {
				return err
			}
			// Reserve the destination before invalidating the old secret.
			f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
			if err != nil {
				return err
			}
			// Windows and some filesystems ignore the requested Unix mode.
			info, err := f.Stat()
			if err != nil || info.Mode().Perm() != 0600 {
				f.Close()
				os.Remove(path)
				return fmt.Errorf("cannot verify private file permissions for %q. Signing secret unchanged", path)
			}
			value, err := client.Webhooks.RotateSigningSecret(cmd.Context(), project, id)
			if err != nil || value == "" {
				f.Close()
				os.Remove(path)
				if err != nil {
					return err
				}
				return fmt.Errorf("rotation returned no signing secret. Rotate again to obtain a usable secret")
			}
			_, writeErr := f.WriteString(value)
			closeErr := f.Close()
			if writeErr != nil || closeErr != nil {
				return fmt.Errorf("signing secret rotated but could not be saved reliably to %q. Rotate again with a new file", path)
			}
			return rt.Out.Render(map[string]any{"id": id, "signing_enabled": true, "secret_file": path})
		},
	}
	rotate.Flags().StringVar(&path, "secret-out", "", "new private file for the signing secret (required)")
	_ = rotate.MarkFlagRequired("secret-out")
	disable := &cobra.Command{
		Use: "disable <webhook-id>", Short: "Stop signing webhook deliveries",
		Example: "  rc webhooks signing disable wh_abc --yes",
		Args:    cobra.ExactArgs(1), Annotations: requiresConfirmation(),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			project, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			id := args[0]
			if err := confirmOrAbort(rt, fmt.Sprintf("Disable signing for webhook %q in project %q? Deliveries will continue without signatures.", id, project)); err != nil {
				return err
			}
			if err := client.Webhooks.DisableSigning(cmd.Context(), project, id); err != nil {
				return err
			}
			return rt.Out.Render(map[string]any{"id": id, "signing_enabled": false})
		},
	}
	cmd.AddCommand(rotate, disable)
	return cmd
}
