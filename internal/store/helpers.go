package store

import (
	"encoding/base64"
	"encoding/json"
)

func jsonDecode(b []byte, v any) error { return json.Unmarshal(b, v) }

func jsonEncode(v any) (string, error) {
	if v == nil {
		return "null", nil
	}
	b, err := json.Marshal(v)
	if err != nil {
		return "null", err
	}
	return string(b), nil
}

func jsonEncodeMap(v map[string]any) (string, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return "", err
	}
	return string(b), nil
}

func base64Decode(s string) ([]byte, error) { return base64.StdEncoding.DecodeString(s) }
