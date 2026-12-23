package skilltestwire_test

import (
	"encoding/json"
	"testing"

	"github.com/422UR4H/HxH_RPG_System/internal/app/wire/skilltestwire"
	se "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
)

func TestFreezingFailure(t *testing.T) {
	d := se.Draft{Kind: se.KindFreezing, Params: se.ParamsInput{Cold: &se.ColdState{Mode: "cold", IntervalSeconds: 17}}}
	got, err := json.Marshal(skilltestwire.DraftOf(d).Params)
	if err != nil || string(got) != `{"cold":{"mode":"cold","intervalSeconds":17,"bar":0,"step":0}}` {
		t.Fatalf("got=%s err=%v", got, err)
	}
}
