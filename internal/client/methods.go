// Copyright TrueNAS 2026
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"
	"encoding/json"
	"strings"
)

// MethodAcceptsField reports whether the connected server's schema for
// method names field anywhere among the parameters it accepts, at any
// nesting level (so an option inside one purpose's variant counts). The
// schema comes from core.get_methods for the method's service and is cached
// per client, like the job flags.
//
// known is false when the metadata could not be fetched or does not list
// the method; callers keep their default behaviour then. The probe exists
// for fields a newer TrueNAS removed (smb.update's aapl_extensions and the
// share option streams on 28.0 builds): a version floor cannot express
// "gone from this build onward" while daily builds move, the schema can.
func (c *Client) MethodAcceptsField(ctx context.Context, method, field string) (accepts, known bool) {
	i := strings.LastIndex(method, ".")
	if i <= 0 {
		return false, false
	}
	service := method[:i]

	c.acceptsMu.Lock()
	defer c.acceptsMu.Unlock()
	byMethod, ok := c.methodAccepts[service]
	if !ok {
		raw, err := c.CallRead(ctx, "core.get_methods", service)
		if err != nil {
			return false, false // not cached: a later call may succeed
		}
		var methods map[string]struct {
			Accepts json.RawMessage `json:"accepts"`
		}
		if err := json.Unmarshal(raw, &methods); err != nil {
			return false, false
		}
		byMethod = make(map[string]json.RawMessage, len(methods))
		for name, m := range methods {
			byMethod[name] = m.Accepts
		}
		if c.methodAccepts == nil {
			c.methodAccepts = make(map[string]map[string]json.RawMessage)
		}
		c.methodAccepts[service] = byMethod
	}
	schema, listed := byMethod[method]
	if !listed {
		return false, false
	}
	return schemaHasField(schema, field), true
}

// schemaHasField reports whether a JSON schema (object, array of argument
// schemas, with $defs, anyOf and nested objects) has a property named field
// anywhere.
func schemaHasField(schema json.RawMessage, field string) bool {
	if len(schema) == 0 {
		return false
	}
	var node any
	if err := json.Unmarshal(schema, &node); err != nil {
		return false
	}
	return walkHasField(node, field)
}

func walkHasField(node any, field string) bool {
	switch v := node.(type) {
	case map[string]any:
		if props, ok := v["properties"].(map[string]any); ok {
			if _, has := props[field]; has {
				return true
			}
		}
		for _, child := range v {
			if walkHasField(child, field) {
				return true
			}
		}
	case []any:
		for _, child := range v {
			if walkHasField(child, field) {
				return true
			}
		}
	}
	return false
}
