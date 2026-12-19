// kcapi must not import pkg/manifest (manifest aliases kcapi core types).

package kcapi

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"strings"
)

// Resource is the shared manifest model for Keycloak resources.
type Resource struct {
	Type       string                 `json:"type"`
	Realm      string                 `json:"realm"`
	Delete     bool                   `json:"delete,omitempty"`
	Data       map[string]interface{} `json:"data"`
	ParentType string                 `json:"parentType,omitempty"` // disambiguates multi-location types (e.g. protocolmapper under clientscope vs client)
}

type RelationshipOperation struct {
	Kind   string          `json:"kind,omitempty"`
	Path   string          `json:"path"`
	Delete bool            `json:"delete,omitempty"`
	Data   json.RawMessage `json:"data,omitempty"`

	Method     string            `json:"-"`
	Template   string            `json:"-"`
	PathParams map[string]string `json:"-"`
}

func (r *RelationshipOperation) RebuildPath() {
	r.Path = buildActualRelationshipPath(r.Template, r.PathParams)
}

// Identifier returns the value of the first identifier field of the type that
// the resource has. The fields come from the identity table of the registry
// (field-overrides.yaml changes them); a type with no entry has "id".
func (r Resource) Identifier() string {
	if fields, ok := defaultIdentifierFields[r.Type]; ok {
		return rawFirstStringField(r.Data, fields)
	}
	return rawStringField(r.Data, "id")
}

// Name returns the value of the display field of the type, from the identity
// table of the registry, or the first name field that the resource has.
func (r Resource) Name() string {
	if name := rawStringField(r.Data, defaultDisplayFields[r.Type]); name != "" {
		return name
	}
	return rawFirstStringField(r.Data, nameFields)
}

// DisplayName returns the first name field that the resource has, or its id.
func (r Resource) DisplayName() string {
	if name := rawFirstStringField(r.Data, nameFields); name != "" {
		return name
	}
	return rawStringField(r.Data, "id")
}

// rawStringField and rawFirstStringField are the untrimmed string helpers moved
// from pkg/manifest alongside the Resource methods; package kcapi's existing
// stringField/firstStringField trim whitespace and must not rebind these reads.
func rawStringField(data map[string]interface{}, key string) string {
	if data == nil {
		return ""
	}

	value, _ := data[key].(string)
	return value
}

func rawFirstStringField(data map[string]interface{}, keys []string) string {
	for _, key := range keys {
		if value := rawStringField(data, key); value != "" {
			return value
		}
	}
	return ""
}

// buildActualRelationshipPath fills the template with URL-path-escaped
// values, so the result is safe to join into a request URL as it is.
func buildActualRelationshipPath(template string, params map[string]string) string {
	return strings.TrimPrefix(RenderPath(template, params), "/")
}

// NewRelationshipOperation makes the operation of a write template. The
// template has no admin prefix (Spec.NormalizeRelationshipPath).
func NewRelationshipOperation(template, method string, params map[string]string, payload interface{}) (RelationshipOperation, error) {
	trimmedTemplate := normalizeRelationshipPath(template)
	if trimmedTemplate == "" {
		return RelationshipOperation{}, fmt.Errorf("relationship template cannot be empty")
	}

	resolvedMethod := strings.ToUpper(strings.TrimSpace(method))
	if resolvedMethod == "" {
		return RelationshipOperation{}, fmt.Errorf("relationship method cannot be empty")
	}

	operation := RelationshipOperation{
		Template:   trimmedTemplate,
		Method:     resolvedMethod,
		PathParams: maps.Clone(params),
	}
	if resolvedMethod == http.MethodDelete {
		operation.Delete = true
	}

	operation.Path = buildActualRelationshipPath(operation.Template, operation.PathParams)

	if payload != nil {
		switch typed := payload.(type) {
		case json.RawMessage:
			operation.Data = append(json.RawMessage(nil), typed...)
		default:
			data, err := json.Marshal(payload)
			if err != nil {
				return RelationshipOperation{}, fmt.Errorf("marshal relationship payload: %w", err)
			}
			operation.Data = data
		}
	}

	return operation, nil
}
