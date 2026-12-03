package client

import "encoding/json"

func decodeJSON(raw []byte, target any) error {
	return json.Unmarshal(raw, target)
}
