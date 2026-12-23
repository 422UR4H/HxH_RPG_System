package statuswire

import "github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"

// Cold distingue a situação e os valores iniciais dos contadores exclusivos da saída.
type Cold struct {
	Mode             string `json:"mode"`
	IntervalSeconds  int    `json:"intervalSeconds,omitempty"`
	Bar              int    `json:"bar"`
	Step             int    `json:"step"`
	Elapsed          *int   `json:"elapsed,omitempty"`
	Descents         *int   `json:"descents,omitempty"`
	UnconsciousRises *int   `json:"unconsciousRises,omitempty"`
}

// ColdIn descarta os contadores da cobrança, mesmo se vierem no pedido.
func ColdIn(c *Cold) *statuseffect.ColdState {
	if c == nil {
		return nil
	}
	return &statuseffect.ColdState{Mode: c.Mode, IntervalSeconds: c.IntervalSeconds, Bar: c.Bar, Step: c.Step}
}

// ColdDraft entrega ao mestre os parâmetros de uma consequência ainda pendente.
func ColdDraft(c *statuseffect.ColdState) *Cold {
	if c == nil {
		return nil
	}
	return &Cold{Mode: c.Mode, IntervalSeconds: c.IntervalSeconds, Bar: c.Bar, Step: c.Step}
}
