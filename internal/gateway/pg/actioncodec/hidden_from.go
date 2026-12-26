package actioncodec

import (
	"encoding/json"

	"github.com/422UR4H/HxH_RPG_System/internal/domain/statuseffect"
	"github.com/google/uuid"
)

// DecodeHiddenFrom lê a projeção agregada das restrições. NULL (ou '{}') = nenhum (nil). Um valor ilegível falha
// FECHADO: devolve o erro (o chamador registra) junto do registro-sentinela do personagem da
// própria linha (charUUID: o ator, ou o reator) — o valor zero de statuseffect.HiddenRecord,
// que esconde de todo leitor que não é o mestre nem o dono e que nenhuma revelação cobre.
func DecodeHiddenFrom(raw []byte, charUUID uuid.UUID) (statuseffect.HiddenFrom, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var m statuseffect.HiddenFrom
	if err := json.Unmarshal(raw, &m); err != nil {
		return statuseffect.HiddenFrom{charUUID: {}}, err
	}
	if len(m) == 0 {
		return nil, nil
	}
	return m, nil
}
