package cli

import (
	"encoding/base64"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/spf13/cobra"

	"github.com/revenuecat/cli/internal/api"
)

var mediaAssetContentTypes = map[string]string{
	".jpg":  "image/jpeg",
	".jpeg": "image/jpeg",
	".png":  "image/png",
	".webp": "image/webp",
	".avif": "image/avif",
	".heic": "image/heic",
	".heif": "image/heif",
}

const mediaAssetMaxBytes = 2 << 20

var errMediaAssetTooLarge = errors.New("the upload limit is 2 MiB")

func loadMediaAsset(path string) (api.CreateMediaAssetRequest, error) {
	contentType, ok := mediaAssetContentTypes[strings.ToLower(filepath.Ext(path))]
	if !ok {
		return api.CreateMediaAssetRequest{}, fmt.Errorf("unsupported image type %q (accepted: jpg, jpeg, png, webp, avif, heic, heif)", path)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return api.CreateMediaAssetRequest{}, err
	}
	if len(data) == 0 {
		return api.CreateMediaAssetRequest{}, fmt.Errorf("image %s is empty", path)
	}
	if len(data) > mediaAssetMaxBytes {
		return api.CreateMediaAssetRequest{}, fmt.Errorf("image %s is %d KB: %w", path, len(data)/1024, errMediaAssetTooLarge)
	}
	return api.CreateMediaAssetRequest{
		Filename:       filepath.Base(path),
		ContentType:    api.CreateMediaAssetRequestContentType(contentType),
		FileDataBase64: base64.StdEncoding.EncodeToString(data),
	}, nil
}

func newMediaAssetsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "media-assets",
		Short: "Manage project images for paywalls (Media Gallery)",
	}
	cmd.AddCommand(newMediaAssetsUploadCmd(), newMediaAssetsListCmd())
	return cmd
}

func newMediaAssetsListCmd() *cobra.Command {
	cmd := fromAPI(ListMediaAssetsBinding)
	cmd.Command.Short = "List media assets in the project Media Gallery"
	cmd.Command.Example = `  rc media-assets list
  rc media-assets list --json | jq '.data.items[].id'`
	cmd.SetRows([]string{"ID", "NAME", "DIMENSIONS", "TYPE", "REFERENCE"}, func(a api.MediaAsset) []string {
		dimensions := ""
		if a.OriginalWidth != nil && a.OriginalHeight != nil {
			dimensions = fmt.Sprintf("%dx%d", *a.OriginalWidth, *a.OriginalHeight)
		}
		reference := a.ObjectName
		if a.AssetBaseURL != nil {
			reference = *a.AssetBaseURL + "/" + a.ObjectName
		}
		return []string{a.ID, a.OriginalName, dimensions, string(a.AssetType), reference}
	})
	return cmd.Command
}

func newMediaAssetsUploadCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "upload <file>",
		Short: "Upload an image to the project Media Gallery",
		Long: `Uploads an image to the project Media Gallery for use in paywalls.

The upload response includes the asset URL. Use that URL to place the image
in a paywall through rc paywalls edit: paste it into the prompt and say where
it goes ("use https://assets.pawwalls.com/… as the hero image").`,
		Example: `  rc media-assets upload ./hero.png
  rc media-assets upload ./hero.png --json`,
		Args: cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			rt := RuntimeFrom(cmd.Context())
			projectID, err := requireProject(rt)
			if err != nil {
				return err
			}
			body, err := loadMediaAsset(args[0])
			if err != nil {
				if errors.Is(err, errMediaAssetTooLarge) {
					rt.Out.Hint("Resize or compress the image to 2 MiB or less, then retry")
				}
				return err
			}
			client, err := rt.API()
			if err != nil {
				return err
			}
			asset, err := client.MediaAssets.Create(cmd.Context(), projectID, body)
			if err != nil {
				return err
			}
			rt.Out.Success(fmt.Sprintf("Uploaded %s (%s, %d KB)", asset.ID, asset.OriginalName, asset.OriginalSize))
			if asset.AssetBaseURL != nil {
				rt.Out.Hint("Reference it from paywall components as " + *asset.AssetBaseURL + "/" + asset.ObjectName)
			}
			return rt.Out.Render(asset)
		},
	}
	CreateMediaAssetFlags{
		Filename:       Handwritten(),
		ContentType:    Handwritten(),
		FileDataBase64: Handwritten(),
	}.Register(cmd)
	return cmd
}
