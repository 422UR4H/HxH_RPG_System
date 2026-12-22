package entity

import "time"

type MatchMap struct {
	MatchUUID     string
	MapUUID       string
	ActiveMapUUID string
	AttachedAt    time.Time
}
