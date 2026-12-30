package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"github.com/santhosh-tekuri/jsonschema/v5"
	"io"
	"net/http"
	"time"
)

const cdxBase = "https://raw.githubusercontent.com/CycloneDX/specification/1.6/schema/"

type schemaPin struct{ URL, SHA256 string }

var schemaPins = []schemaPin{
	{"https://raw.githubusercontent.com/spdx/spdx-spec/v2.3/schemas/spdx-schema.json", "239208b7ac287b3cf5d9a9af23f9d69863971102a5e1587a27a398b43490b89b"},
	{cdxBase + "bom-1.6.schema.json", "3e92dddbc30cf7f6a02b80f0942b1a4cfd4fb1c26f1dfc4310afa9d613cafb93"},
	{cdxBase + "spdx.schema.json", "baa9d3bd1ed57b6751b0887edead6b5063ff53ff7429cf85d476c6c94af0166e"},
	{cdxBase + "jsf-0.82.schema.json", "8bae002c25e723db7ee1f26afde680ae1a2b1a8f6b4b4b0fd65dc3becb090aae"},
}

func hexDigest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }

func pinnedSchema(pin schemaPin, b []byte) (string, error) {
	var id struct {
		ID string `json:"$id"`
	}
	if hexDigest(b) != pin.SHA256 || json.Unmarshal(b, &id) != nil || id.ID == "" {
		return "", fmt.Errorf("schema pin failed for %s", pin.URL)
	}
	return id.ID, nil
}

type schemas struct{ spdx, cdx *jsonschema.Schema }

func loadSchemas() (schemas, error) {
	c := jsonschema.NewCompiler()
	c.LoadURL = func(string) (io.ReadCloser, error) { return nil, fmt.Errorf("unapproved schema reference") }
	client := http.Client{Timeout: 30 * time.Second}
	var ids []string
	for _, pin := range schemaPins {
		resp, err := client.Get(pin.URL)
		if err != nil {
			return schemas{}, err
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 2<<20))
		resp.Body.Close()
		if err != nil || resp.StatusCode != 200 {
			return schemas{}, fmt.Errorf("cannot load pinned schema %s", pin.URL)
		}
		id, err := pinnedSchema(pin, b)
		if err != nil {
			return schemas{}, err
		}
		ids = append(ids, id)
		if err := c.AddResource(id, bytes.NewReader(b)); err != nil {
			return schemas{}, err
		}
	}
	spdx, err := c.Compile(ids[0])
	if err != nil {
		return schemas{}, err
	}
	cdx, err := c.Compile(ids[1])
	if err != nil {
		return schemas{}, err
	}
	return schemas{spdx, cdx}, nil
}

func (s schemas) checkSPDX(b []byte) error {
	var doc map[string]any
	if json.Unmarshal(b, &doc) != nil || s.spdx.Validate(doc) != nil || doc["spdxVersion"] != "SPDX-2.3" || doc["dataLicense"] != "CC0-1.0" || doc["SPDXID"] != "SPDXRef-DOCUMENT" {
		return fmt.Errorf("invalid SPDX 2.3 SBOM")
	}
	if p, _ := doc["packages"].([]any); len(p) == 0 {
		return fmt.Errorf("empty SPDX packages")
	}
	return nil
}
