package service

import mapentity "github.com/422UR4H/HxH_RPG_System/internal/domain/map/entity"

// PrivateDoor identifica o estado que ainda depende da descoberta de cada leitor.
func PrivateDoor(w mapentity.WallSegment) bool {
	return w.WallType == mapentity.WallTypeSecretDoor && !w.Revealed
}

// WallForPlayer mantém a revelação do mestre no tabuleiro. Uma descoberta
// individual só marca a cópia do leitor, inclusive no resultado de um turno.
func WallForPlayer(w mapentity.WallSegment, discovered bool) mapentity.WallSegment {
	if !PrivateDoor(w) {
		return w
	}
	if !discovered {
		return MaskSecretDoorForPlayer(w)
	}
	w.Revealed = true
	return w
}

// MaskSecretDoorForPlayer returns a copy of a secret door that looks like a plain wall,
// preserving all combat-relevant fields (id, material, hp, resistance, move, sense, direction).
func MaskSecretDoorForPlayer(w mapentity.WallSegment) mapentity.WallSegment {
	masked := w
	masked.WallType = mapentity.WallTypeWall
	masked.DoorSubtype = nil
	masked.WindowSubtype = nil
	masked.Open = false
	masked.Locked = false
	return masked
}
