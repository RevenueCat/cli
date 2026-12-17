package cli

import (
	"slices"
	"strings"

	"github.com/spf13/cobra"
)

// Primary API operations behind existing handwritten commands. A mapping means
// the command uses the operation, not that it exposes every field or variant.
// Generated bindings contribute their own operation ID automatically.
var handwrittenOperations = map[string][]string{
	"ads rewards create":   {"create-entitlement-ad-reward", "create-virtual-currency-ad-reward"},
	"ads rewards delete":   {"delete-entitlement-ad-reward", "delete-virtual-currency-ad-reward"},
	"ads rewards list":     {"list-entitlement-ad-rewards", "list-virtual-currency-ad-rewards"},
	"ads rewards show":     {"get-entitlement-ad-reward", "get-virtual-currency-ad-reward"},
	"ads rewards update":   {"update-entitlement-ad-reward", "update-virtual-currency-ad-reward"},
	"ads status":           {"list-ads-onboarding", "get-admob-connection", "list-ad-integration-warnings", "list-ad-sandbox-events"},
	"ads units refresh":    {"refresh-ad-units"},
	"apps create":          {"create-app"},
	"apps delete":          {"delete-app"},
	"apps keys":            {"list-app-public-api-keys"},
	"apps list":            {"list-apps"},
	"apps show":            {"get-app"},
	"apps storekit-config": {"get-app-storekit-config"},
	"apps update":          {"update-app"},
	"audiences create":     {"create-audience"},
	"audiences filters":    {"get-audience-filter-options"},
	"audiences list":       {"list-audiences"},
	"audiences preview":    {"preview-audience"},
	"audiences show":       {"get-audience"},
	"audiences update":     {"update-audience"},
	"audit":                {"list-audit-logs"},
	"charts export":        {"create-chart-subscriber-list-export"},
	"charts export-status": {"get-chart-subscriber-list-export"},
	"charts options":       {"get-chart-options"},
	"charts show":          {"get-chart-data"},

	"customer-center show":   {"get-project-customer-center"},
	"customer-center update": {"update-project-customer-center"},
	"customers ads":          {"get-customer-ad-stats", "list-customer-ad-reward-grants", "list-customer-events"},

	"customers block":             {"block-customer"},
	"customers blocked":           {"list-blocked-customers"},
	"customers clear-override":    {"assign-customer-offering"},
	"customers grant":             {"grant-customer-entitlement"},
	"customers list":              {"list-customers"},
	"customers override-offering": {"assign-customer-offering"},
	"customers restore-google":    {"restore-purchase-by-order-id"},
	"customers revoke":            {"revoke-customer-granted-entitlement"},
	"customers set-attribute":     {"set-customer-attributes"},
	"customers show":              {"get-customer", "list-purchases", "list-subscriptions", "list-customer-active-entitlements"},
	"customers transfer":          {"transfer-customer-data"},
	"customers unblock":           {"unblock-customer"},
	"discounts codes create":      {"create-discount-codes"},
	"discounts codes delete":      {"delete-discount-code"},
	"discounts create":            {"create-discount"},
	"discounts disable":           {"disable-discount"},
	"discounts enable":            {"enable-discount"},
	"discounts update":            {"update-discount-offer"},
	"entitlements archive":        {"archive-entitlement"},
	"entitlements attach":         {"attach-products-to-entitlement"},
	"entitlements detach":         {"detach-products-from-entitlement"},
	"entitlements restore":        {"unarchive-entitlement"},
	"experiments create":          {"create-experiment"},
	"experiments delete":          {"delete-experiment"},
	"experiments iterations":      {"list-experiment-iterations"},
	"experiments list":            {"list-experiments"},
	"experiments pause":           {"pause-experiment"},
	"experiments results":         {"get-experiment-results"},
	"experiments resume":          {"resume-experiment"},
	"experiments show":            {"get-experiment"},
	"experiments start":           {"start-experiment"},
	"experiments stop":            {"stop-experiment"},
	"experiments update":          {"update-experiment"},
	"flows create":                {"create-flow"},
	"flows delete":                {"delete-flow"},
	"flows duplicate":             {"duplicate-flow"},
	"flows publish":               {"publish-flow"},
	"flows show":                  {"get-flow"},
	"flows unpublish":             {"unpublish-flow"},
	"flows update":                {"update-flow"},
	"flows validate":              {"validate-flow"},

	"fonts upload":                 {"create-font"},
	"integrations create":          {"create-integration"},
	"integrations delete":          {"delete-integration"},
	"integrations deliveries list": {"list-integration-event-deliveries"},
	"integrations deliveries show": {"get-integration-event-deliveries"},
	"integrations show":            {"get-integration"},
	"integrations update":          {"update-integration"},

	"integrations vendors show": {"get-integration-vendor"},

	"media-assets upload": {"create-media-asset"},
	"metrics":             {"get-overview-metrics"},
	"offerings archive":   {"archive-offering"},
	"offerings create":    {"create-offering"},
	"offerings duplicate": {"duplicate-offering"},
	"offerings restore":   {"unarchive-offering"},
	"offerings update":    {"update-offering"},
	"packages attach":     {"attach-products-to-package"},
	"packages create":     {"create-packages"},
	"packages detach":     {"detach-products-from-package"},
	"packages list":       {"list-offerings", "list-packages"},
	"packages update":     {"update-package"},
	"paywalls attach":     {"update-paywall"},
	"paywalls delete":     {"delete-paywall"},
	"paywalls detach":     {"update-paywall"},
	"paywalls edit":       {"update-paywall"},
	"paywalls generate":   {"create-paywall"},

	"paywalls publish":          {"publish-paywall"},
	"paywalls unpublish":        {"unpublish-paywall"},
	"products archive":          {"archive-product"},
	"products create":           {"create-product"},
	"products prices":           {"list-prices"},
	"products prices set":       {"create-product-prices", "update-product-price"},
	"products push":             {"create-product-in-store"},
	"products restore":          {"unarchive-product"},
	"products show":             {"get-product", "get-product-store-state"},
	"products store apply":      {"apply-product-store-state-plan"},
	"products store discard":    {"discard-product-store-state-plan"},
	"products store list":       {"list-product-store-state-plans"},
	"products store plan":       {"create-product-store-state-plan", "plan-product-store-state-plan"},
	"products store screenshot": {"create-product-store-state-review-screenshot"},
	"products store show":       {"get-product-store-state-plan"},
	"products update":           {"update-product"},
	"projects create":           {"create-project"},
	"projects list":             {"list-projects"},

	"purchases refund":     {"refund-purchase"},
	"subscriptions cancel": {"cancel-subscription"},

	"subscriptions extend":         {"extend-subscription"},
	"subscriptions management-url": {"get-authorized-subscription-management-url"},
	"subscriptions refund":         {"refund-subscription"},

	"targeting create":           {"create-targeting-rule"},
	"targeting delete":           {"delete-targeting-rule"},
	"targeting list":             {"list-targeting-rules"},
	"targeting show":             {"get-targeting-rule"},
	"targeting update":           {"update-targeting-rule"},
	"virtual-currencies archive": {"archive-virtual-currency"},
	"virtual-currencies create":  {"create-virtual-currency"},
	"virtual-currencies delete":  {"delete-virtual-currency"},

	"virtual-currencies restore": {"unarchive-virtual-currency"},
	"virtual-currencies show":    {"get-virtual-currency"},
	"virtual-currencies update":  {"update-virtual-currency"},
	"webhooks create":            {"create-webhook-integration"},
	"webhooks update":            {"update-webhook-integration"},
}

var coverageNotes = map[string]string{
	"preview-audience":                  "The CLI accepts rules. Use rc api for a saved audience_uuid.",
	"list-customer-active-entitlements": "Available in the interactive customer browser.",
}

// Derive generated bindings from the actual Cobra tree, even for commands
// that are also used as part of a handwritten workflow.
func apiBindings(root *cobra.Command) map[string][]string {
	bindings := map[string][]string{}
	var visit func(*cobra.Command)
	visit = func(cmd *cobra.Command) {
		path := commandPath(cmd)
		if id := cmd.Annotations[operationAnnotation]; id != "" {
			bindings[id] = append(bindings[id], path)
		}
		for _, id := range handwrittenOperations[strings.TrimPrefix(path, "rc ")] {
			bindings[id] = append(bindings[id], path)
		}
		for _, child := range cmd.Commands() {
			visit(child)
		}
	}
	visit(root)
	for _, paths := range bindings {
		slices.Sort(paths)
	}
	return bindings
}
