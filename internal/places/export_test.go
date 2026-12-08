package places

import "encoding/json"

// UnmarshalJSONForTest reads a visibility from JSON, as a request does.
func (v *Visibility) UnmarshalJSONForTest(s string) error { return json.Unmarshal([]byte(s), v) }
