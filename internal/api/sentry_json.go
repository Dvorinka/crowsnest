package api

import "encoding/json"

func jsonMarshal(v any) ([]byte, error)                 { return json.Marshal(v) }
func jsonUnmarshal(raw []byte, out any) error           { return json.Unmarshal(raw, out) }
func jsonValid(raw []byte) bool                         { return json.Valid(raw) }
func stringFieldOf(m map[string]any, key string) string { s, _ := m[key].(string); return s }
