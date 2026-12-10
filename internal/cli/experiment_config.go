package cli

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"

	"github.com/revenuecat/cli/internal/api"
)

const maxExperimentConfigBytes = 1 << 20

func readJSONConfig(path string, out any) error {
	return readJSONConfigWithLimit(path, out, maxExperimentConfigBytes)
}

func readJSONConfigWithLimit(path string, out any, maxBytes int64) error {
	data, err := readConfigBytes(path, maxBytes)
	if err != nil {
		return err
	}
	return decodeConfig(data, out)
}

// readJSONConfigForRequest is readJSONConfigWithLimit plus a check that the
// raw file has every key the generated request type out requires. Use it when
// out is a generated request type: decoding first would turn a missing
// required key into "" / {} / null and send it.
func readJSONConfigForRequest(path string, out any, maxBytes int64) error {
	data, err := readConfigBytes(path, maxBytes)
	if err != nil {
		return err
	}
	if err := api.CheckRequiredKeys(data, out); err != nil {
		return err
	}
	return decodeConfig(data, out)
}

func readConfigBytes(path string, maxBytes int64) ([]byte, error) {
	var reader io.Reader
	if path == "-" {
		reader = os.Stdin
	} else {
		file, err := os.Open(path)
		if err != nil {
			return nil, err
		}
		defer file.Close()
		reader = file
	}
	data, err := io.ReadAll(io.LimitReader(reader, maxBytes+1))
	if err != nil {
		return nil, err
	}
	if int64(len(data)) > maxBytes {
		return nil, fmt.Errorf("config exceeds %d MiB", maxBytes>>20)
	}
	return data, nil
}

func decodeConfig(data []byte, out any) error {
	decoder := json.NewDecoder(bytes.NewReader(data))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(out); err != nil {
		return fmt.Errorf("invalid config JSON: %w", err)
	}
	if decoder.Decode(new(any)) != io.EOF {
		return fmt.Errorf("config must contain one JSON object")
	}
	return nil
}

func compactJSON(v any) string {
	data, _ := json.Marshal(v)
	return string(data)
}

// Developer API v2 rejects experiment targeting_conditions outright, so catch it
// before any request with a pointer to audience_id instead of a generic unknown-field error.
var errTargetingConditionsUnsupported = errors.New("targeting_conditions is no longer supported; use audience_id (an audience ID, or null to target everyone)")
