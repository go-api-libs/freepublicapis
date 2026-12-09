// Package openapi parses, validates and writes OpenAPI specifications: it
// loads a document from JSON or YAML, checks it against the specification,
// and lets a caller format and change it before writing it out as JSON.
//
// It is the foundation of a family of tools for comparing, editing,
// flattening, deduplicating, enriching and generating code from
// specifications, each of which operates on the [Document] defined here.
package openapi
