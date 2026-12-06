package pipelineapi

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/url"
	"strings"
)

func validateCurlParameters(parameters map[string]any) error {
	var input struct {
		URL          string            `json:"url"`
		Method       string            `json:"method"`
		Timeout      int               `json:"timeout_seconds"`
		AbortOnError bool              `json:"abort_on_error"`
		SendContext  bool              `json:"send_context"`
		Query        map[string]string `json:"query"`
	}
	raw, err := json.Marshal(parameters)
	if err != nil || len(raw) > 16<<10 {
		return errors.New("invalid curl parameters")
	}
	decoder := json.NewDecoder(bytes.NewReader(raw))
	decoder.DisallowUnknownFields()
	if err = decoder.Decode(&input); err != nil {
		return errors.New("invalid curl parameters")
	}
	endpoint, err := url.Parse(input.URL)
	if err != nil || len(input.URL) > 4096 || endpoint.Hostname() == "" || endpoint.User != nil || endpoint.Fragment != "" || endpoint.Scheme != "http" && endpoint.Scheme != "https" {
		return errors.New("curl requires an absolute HTTP or HTTPS URL without user info or fragment")
	}
	if input.Timeout < 1 || input.Timeout > 14400 {
		return errors.New("curl timeout_seconds must be between 1 and 14400")
	}
	if input.Method != "" && input.Method != "GET" && input.Method != "POST" || input.SendContext && input.Method != "POST" {
		return errors.New("curl requires GET or POST, and sending the full context requires POST")
	}
	if len(input.Query) > 32 {
		return errors.New("curl accepts at most 32 query parameters")
	}
	for name, pointer := range input.Query {
		if len(name) == 0 || len(name) > 128 || len(pointer) > 256 || !strings.HasPrefix(pointer, "/") {
			return errors.New("curl query values must be bounded JSON pointers")
		}
	}
	return nil
}
