package cli

import (
	"fmt"

	"github.com/google/uuid"
	"github.com/spf13/cobra"
)

func newWebhookTestCmd() *cobra.Command {
	annotations := requiresConfirmation()
	annotations[annotationSurface] = surfaceExperimental
	return &cobra.Command{
		Use: "test <webhook-id>", Short: "Send a sandbox TEST event to the configured webhook",
		Long:    "Send a sandbox TEST event and show its payload, HTTP status, response headers and up to 1,024 characters of response text. Receiver output may contain sensitive data. Exits nonzero on failed delivery.",
		Example: "  rc webhooks test wh_abc --yes",
		Args:    cobra.ExactArgs(1), Annotations: annotations,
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
			if err := confirmOrAbort(rt, fmt.Sprintf("Send a TEST event to webhook %q in project %q?", id, project)); err != nil {
				return err
			}
			result, err := client.Webhooks.SendTest(cmd.Context(), project, id)
			if err != nil {
				return err
			}
			if err := rt.Out.RenderJSON(result); err != nil {
				return err
			}
			if !result.Successful {
				return &SilentExitError{Code: 1}
			}
			return nil
		},
	}
}

func newWebhookRetryCmd() *cobra.Command {
	annotations := requiresConfirmation()
	annotations[annotationSurface] = surfaceExperimental
	return &cobra.Command{
		Use: "retry <webhook-id> <event-id>", Short: "Request another attempt for a failed webhook delivery",
		Long:    "Retry the standard webhook delivery using the original event ID. Qualified trial deliveries are excluded. Acceptance does not confirm delivery. Check delivery history for the result.",
		Example: "  rc webhooks retry wh_abc 1d075904-4656-4f45-a733-f3563c583841 --yes",
		Args:    cobra.ExactArgs(2), Annotations: annotations,
		RunE: func(cmd *cobra.Command, args []string) error {
			event, err := uuid.Parse(args[1])
			if err != nil {
				return usageError{fmt.Errorf("event ID must be a UUID")}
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
			if err := confirmOrAbort(rt, fmt.Sprintf("Resend customer event %s to webhook %q in project %q?", event, id, project)); err != nil {
				return err
			}
			result, err := client.Webhooks.Retry(cmd.Context(), project, id, event)
			if err != nil {
				return err
			}
			return rt.Out.Render(result)
		},
	}
}
