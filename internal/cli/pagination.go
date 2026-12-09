package cli

import (
	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

func mapPageOutput[T, U any](page *api.Page[T], convert func(*T) U) api.Page[U] {
	result := api.Page[U]{NextPage: page.NextPage, Object: page.Object, URL: page.URL}
	if page.Items != nil {
		result.Items = make([]U, len(page.Items))
		for i := range page.Items {
			result.Items[i] = convert(&page.Items[i])
		}
	}
	return result
}

// addListPaginationFlags binds --limit / --cursor.
func addListPaginationFlags(cmd *cobra.Command, opts *api.ListOptions) {
	cmd.Flags().IntVar(&opts.Limit, "limit", 0, "max results per page (server default if unset)")
	cmd.Flags().StringVar(&opts.StartingAfter, "cursor", "", "item ID to start after (pagination)")
}

// hintMoreResults prints the next-page hint (human output only).
func hintMoreResults[T any](rt *Runtime, page *api.Page[T]) {
	if rt.Globals.JSON {
		return
	}
	if cursor := page.NextCursor(); cursor != "" {
		rt.Out.Info("more results — pass --cursor " + cursor + " for the next page")
	}
}
