package cli

import (
	"encoding/base64"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

const reviewScreenshotMaxBytes = 8 << 20

func newProductsStoreScreenshotCmd() *cobra.Command {
	var file string
	var planOnly bool
	var timeout time.Duration
	cmd := &cobra.Command{
		Use:         "screenshot [product-id]",
		Annotations: requiresConfirmationWhen("Unless --plan-only is set, non-interactive runs require --yes before uploading and interactive runs ask before applying changes."),
		Short:       "Attach a real App Review screenshot to an App Store Product",
		Long: `Uploads a paywall screenshot to RevenueCat and attaches it to the Product
through a store-state plan, replacing the automatic placeholder. Omit the
product-id in a terminal to pick from a list.

The plan's diff is shown before applying, like rc products store sync. Pass
--plan-only to create and review the plan without applying it; apply it later
with rc products store apply <plan-id>.

Apple accepts PNG or JPEG portrait iPhone screenshots at its exact sizes (for
example 640x1136 or 1290x2796); other sizes are rejected when uploading.

Confirmation: prompts under TTY; pass --yes to skip. Required under --no-input.`,
		Example: `  rc products store screenshot prod_abc --file paywall.png
  rc products store screenshot prod_abc --file paywall.png --yes --json --no-input
  rc products store screenshot prod_abc --file paywall.png --plan-only --json --no-input`,
		Args: cobra.MaximumNArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			if file == "" {
				return fmt.Errorf("a screenshot image is required: pass --file <path to .png or .jpg>")
			}
			productID, err := requireID(rt, argAt(args, 0), "product", func() ([]PickerItem, error) {
				return productPickerItems(cmd.Context(), client, projectID)
			})
			if err != nil {
				return err
			}
			data, err := os.ReadFile(file)
			if err != nil {
				return fmt.Errorf("read screenshot: %w", err)
			}
			if len(data) == 0 {
				return fmt.Errorf("screenshot %s is empty", file)
			}
			if len(data) > reviewScreenshotMaxBytes {
				return fmt.Errorf("screenshot %s is %d KB; the upload limit is 8 MiB", file, len(data)/1024)
			}
			contentType := api.CreateProductStoreStateReviewScreenshotRequestContentType(http.DetectContentType(data))
			if !contentType.Valid() {
				return fmt.Errorf("screenshot %s is %s; Apple accepts PNG or JPEG review screenshots", file, contentType)
			}
			filename := filepath.Base(file)
			// A run that can't prompt can only apply with --yes. Settle that
			// before uploading, so a refusal leaves nothing behind. Interactive
			// runs still ask after the preview.
			if !planOnly && !rt.CanPrompt() {
				if err := confirmOrAbort(rt, fmt.Sprintf("Attach %s to %s in App Store Connect?", filename, productID)); err != nil {
					return err
				}
			}
			product, err := client.Products.Get(cmd.Context(), projectID, productID)
			if err != nil {
				return err
			}

			rt.Out.Info(fmt.Sprintf("Uploading review screenshot %s (%d KB)…", filename, len(data)/1024))
			screenshot, err := client.StoreStatePlans.CreateReviewScreenshot(cmd.Context(), projectID, product.AppID, api.CreateProductStoreStateReviewScreenshotRequest{
				Filename:       filename,
				ContentType:    contentType,
				FileDataBase64: base64.StdEncoding.EncodeToString(data),
			})
			if err != nil {
				return err
			}

			states := []api.StoreStatePlanDesiredState{{
				ProductID: productID,
				Store:     "app_store",
				StoreState: map[string]any{
					"review_information": map[string]any{
						"screenshot": map[string]any{"asset_id": screenshot.ID},
					},
				},
			}}
			plan, err := createAndWaitForStoreStatePlan(cmd.Context(), rt, client, projectID, states, timeout)
			if err != nil {
				return err
			}
			printStoreStatePlanPreview(rt, plan)
			if err := validatePlannedStoreState(plan); err != nil {
				return err
			}
			if planOnly {
				return renderStoreStatePlanResult(rt, plan)
			}
			return applyStoreStatePlan(cmd.Context(), rt, client, projectID, plan, timeout)
		},
	}
	cmd.Flags().StringVarP(&file, "file", "f", "", "screenshot image to upload (.png or .jpg)")
	cmd.Flags().BoolVar(&planOnly, "plan-only", false, "create and review the persisted plan without applying it")
	cmd.Flags().DurationVar(&timeout, "timeout", 5*time.Minute, "maximum time to wait for planning and apply")
	CreateProductStoreStateReviewScreenshotFlags{
		Filename:       Handwritten("file"),
		ContentType:    Handwritten("file"),
		FileDataBase64: Handwritten("file"),
	}.Register(cmd)
	return cmd
}

// renderLiveStoreState prints the live store read under the product: status,
// next effective prices per territory, localizations, and App Review
// metadata — the fields agents kept asking `products show` for.
func renderLiveStoreState(rt *Runtime, state *api.LiveStoreState) {
	rt.Out.Blank()
	rt.Out.Title("Live store state — " + state.Store)
	if state.StoreStatus != nil {
		rt.Out.Field("Store status", state.StoreStatus.Status)
	}
	if state.Common != nil {
		if state.Common.Pricing != nil && len(state.Common.Pricing.TerritoryPrices) > 0 {
			territories := make([]string, 0, len(state.Common.Pricing.TerritoryPrices))
			for territory := range state.Common.Pricing.TerritoryPrices {
				territories = append(territories, territory)
			}
			sort.Strings(territories)
			for _, territory := range territories {
				price := state.Common.Pricing.TerritoryPrices[territory]
				label := fmt.Sprintf("%.2f %s", float64(price.AmountMicros)/1e6, price.Currency)
				note := ""
				if price.StartDate != nil && *price.StartDate != "" {
					note = "scheduled — starts " + *price.StartDate
				}
				rt.Out.Field("Price "+territory, label, note)
			}
		}
		if state.Common.Availability != nil {
			available := 0
			for _, ok := range state.Common.Availability.Territories {
				if ok {
					available++
				}
			}
			rt.Out.Field("Availability", fmt.Sprintf("%d of %d territories", available, len(state.Common.Availability.Territories)))
		}
		if len(state.Common.Localizations) > 0 {
			locales := make([]string, 0, len(state.Common.Localizations))
			for locale := range state.Common.Localizations {
				locales = append(locales, locale)
			}
			sort.Strings(locales)
			rt.Out.Field("Localizations", strings.Join(locales, ", "))
		}
	}
	if state.Store == "app_store" && state.StoreState != nil {
		if review, ok := state.StoreState["review_information"].(map[string]any); ok {
			notes, _ := review["notes"].(string)
			if notes != "" {
				rt.Out.Field("Review notes", "provided", "required for App Review")
			} else {
				rt.Out.Field("Review notes", "not provided", "required for App Review")
			}
			if review["screenshot"] != nil {
				rt.Out.Field("Review screenshot", "attached")
			} else {
				rt.Out.Field("Review screenshot", "not attached", "rc products store screenshot <id> --file paywall.png")
			}
		}
	}
}
