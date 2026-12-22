package apns

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/google/uuid"
)

func TestInteractiveRequestPayload(t *testing.T) {
	id := uuid.New()
	for _, test := range []struct {
		preview  *RequestPreview
		category string
	}{
		{nil, "orbipin.request.review"},
		{&RequestPreview{"request.quick.timer", []string{"Agent", "60"}}, "orbipin.request.quick"},
		{&RequestPreview{"request.quick.timer", []string{strings.Repeat("X", 4210)}}, "orbipin.request.review"},
	} {
		b, err := InteractiveRequestPayload(id, test.preview)
		if err != nil {
			t.Fatal(err)
		}
		var req struct {
			APS struct {
				Category string
				Alert    map[string]any
			}
			OrbiPin struct{ OnTap map[string]string }
		}
		if err = json.Unmarshal(b, &req); err != nil {
			t.Fatal(err)
		}
		if req.APS.Category != test.category || len(req.OrbiPin.OnTap) != 1 || req.OrbiPin.OnTap["requestId"] != id.String() {
			t.Fatal(string(b))
		}
		if test.category == "orbipin.request.review" && req.APS.Alert["loc-args"] != nil {
			t.Fatal("generic message leaked preview")
		}
	}
}
