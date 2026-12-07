package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
	"github.com/revenuecat/cli/internal/output"
)

var fontContentTypes = map[string]api.CreateFontRequestContentType{
	".ttf": "font/ttf",
	".otf": "font/otf",
}

const fontMaxBytes = 5 << 20

var errFontTooLarge = errors.New("the upload limit is 5 MiB")

func loadFont(path string) (api.CreateFontRequest, error) {
	contentType, ok := fontContentTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return api.CreateFontRequest{}, fmt.Errorf("unsupported font type %q (accepted: ttf, otf)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return api.CreateFontRequest{}, err
	}
	if len(data) == 0 {
		return api.CreateFontRequest{}, fmt.Errorf("font %s is empty", path)
	}
	if len(data) > fontMaxBytes {
		return api.CreateFontRequest{}, fmt.Errorf("font %s is %d KB: %w", path, len(data)/1024, errFontTooLarge)
	}
	return api.CreateFontRequest{
		Filename:       filepath.Base(path),
		ContentType:    contentType,
		FileDataBase64: base64.StdEncoding.EncodeToString(data),
	}, nil
}

func newFontsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "fonts",
		Short: "Manage custom fonts for paywalls",
	}
	cmd.AddCommand(newFontsUploadCmd(), newFontsListCmd())
	return cmd
}

func newFontsListCmd() *cobra.Command {
	var opts api.ListOptions
	cmd := &cobra.Command{
		Use:   "list",
		Short: "List fonts uploaded to the project",
		Example: `  rc fonts list
  rc fonts list --json | jq '.data.items[].font_key'`,
		RunE: func(cmd *cobra.Command, _ []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			page, err := client.Fonts.List(cmd.Context(), projectID, &opts)
			if err != nil {
				return err
			}

			rows := make([][]string, 0, len(page.Items))
			for _, f := range page.Items {
				rows = append(rows, []string{f.ID, f.Name, f.FamilyName, string(f.Style), strconv.Itoa(f.Weight), f.FontKey})
			}
			if err := rt.Out.RenderTable(output.Table{
				Columns: []string{"ID", "NAME", "FAMILY", "STYLE", "WEIGHT", "FONT KEY"},
				Rows:    rows,
				Raw:     page,
			}); err != nil {
				return err
			}
			hintMoreResults(rt, page)
			return nil
		},
	}
	addListPaginationFlags(cmd, &opts)
	return cmd
}

func newFontsUploadCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "upload <file>",
		Short: "Upload a font to the project for use in Paywalls",
		Long: `Uploads a ttf/otf font file to the project.

The response's font_key (RCFM:…) is the reference. The server registers the
font project-wide automatically — no further setup call is needed.

Use the font through rc paywalls edit: name the key explicitly in the prompt
and say which text to apply it to ("set headings to font_name RCFM:…"). The
editor does not list custom fonts, so always name the key.

Preview screenshots may not render CLI-referenced custom fonts; verify in the
dashboard builder URL.`,
		Example: `  rc fonts upload ./Inter-Bold.ttf
  rc fonts upload ./Inter-Bold.ttf --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			body, err := loadFont(args[0])
			if err != nil {
				if errors.Is(err, errFontTooLarge) {
					rt.Out.Hint("Use a font file of 5 MiB or less, then retry")
				}
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			font, err := client.Fonts.Create(cmd.Context(), projectID, body)
			if err != nil {
				var apiErr *api.APIError
				if errors.As(err, &apiErr) && apiErr.Status == 409 {
					rt.Out.Hint("This font style is already uploaded — run `rc fonts list` to find it and reference it by its font key")
				}
				return err
			}
			rt.Out.Success(fmt.Sprintf("Uploaded %s (%s, %s %d)", font.ID, font.Name, font.Style, font.Weight))
			rt.Out.Hint("Reference it from paywall components as " + font.FontKey)
			return rt.Out.Render(font)
		},
	}
}
