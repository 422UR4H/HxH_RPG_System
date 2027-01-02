// Package repository reúne os erros que fazem parte dos contratos dos repositórios.
package repository

import "errors"

var (
	ErrCampaignNotFound       = errors.New("campaign not found in database")
	ErrEnrollmentNotFound     = errors.New("enrollment not found in database")
	ErrMapNotFound            = errors.New("map not found")
	ErrMapInUse               = errors.New("mapa em uso por uma partida")
	ErrMatchNotFound          = errors.New("match not found in database")
	ErrMatchStartUncertain    = errors.New("resultado da gravação do início desconhecido")
	ErrNPCAlreadyInMatch      = errors.New("npc already in match")
	ErrNPCNotInMatch          = errors.New("npc not found in match")
	ErrSheetNotEligibleNPC    = errors.New("character sheet is not an npc")
	ErrMatchMapNotFound       = errors.New("match map not found")
	ErrScenarioNotFound       = errors.New("scenario not found in database")
	ErrCharacterSheetNotFree  = errors.New("a ficha está submetida ou aceita")
	ErrCharacterSheetNotFound = errors.New("character sheet not found in database")
	ErrSubmissionNotFound     = errors.New("submission not found in database")
	ErrNickConflict           = errors.New("nick conflict in campaign")
	ErrEmailNotFound          = errors.New("user email not found")
)
