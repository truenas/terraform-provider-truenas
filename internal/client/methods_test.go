// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"testing"
)

func TestSchemaHasField(t *testing.T) {
	// Shaped like core.get_methods output: accepts is a list of argument
	// schemas; nested variants sit under anyOf and $defs.
	schema := json.RawMessage(`[
	  {"type": "integer", "title": "id"},
	  {"type": "object", "title": "data",
	   "properties": {
	     "name": {"type": "string"},
	     "options": {"anyOf": [
	        {"$ref": "#/$defs/Legacy"},
	        {"type": "object", "properties": {"hostsallow": {"type": "array"}}}
	     ]}
	   },
	   "$defs": {"Legacy": {"type": "object", "properties": {"streams": {"type": "boolean"}, "recyclebin": {"type": "boolean"}}}}
	  }
	]`)
	for field, want := range map[string]bool{
		"name": true, "hostsallow": true, "streams": true, "recyclebin": true,
		"aapl_extensions": false, "options": true, "Legacy": false, "title": false,
	} {
		if got := schemaHasField(schema, field); got != want {
			t.Errorf("schemaHasField(%q) = %v, want %v", field, got, want)
		}
	}
	if schemaHasField(nil, "name") || schemaHasField(json.RawMessage(`not json`), "name") {
		t.Error("empty or invalid schema must report false")
	}
}
