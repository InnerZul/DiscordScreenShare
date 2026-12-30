package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"unicode/utf16"

	"github.com/syndtr/goleveldb/leveldb"
)

const (
	apexStoreName  = "ApexExperimentStore"
	videoGuardName = "2026-08-video-guard"
	// MurmurHash3 x86-32 de "2026-08-video-guard", seed 0.
	videoGuardHash = "3022613762"

	preferredApexKey = "_https://discord.com\x00\x01ApexExperimentStore"
)

// findApexStoreKey localiza a chave do store persistido pelo Discord.
func findApexStoreKey(db *leveldb.DB) ([]byte, error) {
	preferred := []byte(preferredApexKey)
	if _, err := db.Get(preferred, nil); err == nil {
		return preferred, nil
	} else if err != leveldb.ErrNotFound {
		return nil, fmt.Errorf("ler chave preferida do Apex: %w", err)
	}

	iterator := db.NewIterator(nil, nil)
	defer iterator.Release()

	var matches [][]byte
	for iterator.Next() {
		key := append([]byte(nil), iterator.Key()...)
		lowerKey := bytes.ToLower(key)
		if bytes.Contains(lowerKey, []byte("discord")) && bytes.Contains(key, []byte(apexStoreName)) {
			matches = append(matches, key)
		}
	}
	if err := iterator.Error(); err != nil {
		return nil, fmt.Errorf("procurar ApexExperimentStore: %w", err)
	}
	if len(matches) == 0 {
		return nil, fmt.Errorf("ApexExperimentStore não encontrado no LevelDB")
	}
	if len(matches) > 1 {
		return nil, fmt.Errorf("mais de um ApexExperimentStore encontrado; informe o LevelDB correto")
	}
	return matches[0], nil
}

// enableScreenShareInValue altera somente o override do video guard.
// A variante 0 não existe em variations; o Discord usa defaultConfig,
// que contém videoEnabled:true no bundle analyzed.
func enableScreenShareInValue(value []byte) ([]byte, error) {
	root, prefix, utf16Encoded, err := parseStoredValue(value)
	if err != nil {
		return nil, err
	}
	state, overrides, err := apexStateAndOverrides(root)
	if err != nil {
		return nil, err
	}

	overrides[videoGuardName] = map[string]any{
		"hashedName":              json.Number(videoGuardHash),
		"variantId":               json.Number("0"),
		"isOverride":              true,
		"isAppLaunch":             false,
		"exposureTrackingEnabled": false,
	}
	state["clientOverrides"] = overrides

	return marshalStoredValue(root, prefix, utf16Encoded)
}

// isScreenSharePermanentlyEnabled informa se o override permanente foi gravado.
func isScreenSharePermanentlyEnabled(value []byte) (bool, error) {
	root, _, _, err := parseStoredValue(value)
	if err != nil {
		return false, err
	}
	_, overrides, err := apexStateAndOverrides(root)
	if err != nil {
		return false, err
	}

	raw, exists := overrides[videoGuardName]
	if !exists {
		return false, nil
	}
	override, ok := raw.(map[string]any)
	if !ok {
		return false, fmt.Errorf("override %s inválido: %T", videoGuardName, raw)
	}
	variant, ok := override["variantId"].(json.Number)
	if !ok {
		return false, fmt.Errorf("variantId do override %s inválido: %T", videoGuardName, override["variantId"])
	}
	return variant.String() == "0", nil
}

// disableScreenShareInValue remove somente o override permanente do video guard.
func disableScreenShareInValue(value []byte) ([]byte, error) {
	root, prefix, utf16Encoded, err := parseStoredValue(value)
	if err != nil {
		return nil, err
	}
	state, overrides, err := apexStateAndOverrides(root)
	if err != nil {
		return nil, err
	}
	if _, exists := overrides[videoGuardName]; !exists {
		return value, nil
	}

	delete(overrides, videoGuardName)
	state["clientOverrides"] = overrides
	return marshalStoredValue(root, prefix, utf16Encoded)
}

func apexStateAndOverrides(root map[string]any) (map[string]any, map[string]any, error) {
	state, ok := root["_state"].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("_state inválido no ApexExperimentStore")
	}

	var overrides map[string]any
	if raw, exists := state["clientOverrides"]; exists && raw != nil {
		overrides, ok = raw.(map[string]any)
		if !ok {
			return nil, nil, fmt.Errorf("clientOverrides inválido: %T", raw)
		}
	} else {
		overrides = make(map[string]any)
	}
	return state, overrides, nil
}

// parseStoredValue decodifica o envelope do LevelDB do Chromium.
// O primeiro byte identifica a codificação; o JSON pode estar em UTF-8 ou UTF-16LE.
func parseStoredValue(value []byte) (map[string]any, byte, bool, error) {
	if len(value) < 2 {
		return nil, 0, false, fmt.Errorf("valor do Apex vazio ou truncado")
	}

	prefix := value[0]
	payload := value[1:]
	var root map[string]any
	if err := decodeJSON(payload, &root); err == nil {
		return root, prefix, false, nil
	}

	text, err := decodeUTF16LE(payload)
	if err != nil {
		return nil, 0, false, fmt.Errorf("decodificar valor do Apex: %w", err)
	}
	if err := decodeJSON([]byte(text), &root); err != nil {
		return nil, 0, false, fmt.Errorf("JSON inválido no ApexExperimentStore: %w", err)
	}
	return root, prefix, true, nil
}

func decodeJSON(payload []byte, root *map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(payload))
	decoder.UseNumber()
	return decoder.Decode(root)
}

func decodeUTF16LE(payload []byte) (string, error) {
	if len(payload)%2 != 0 {
		return "", fmt.Errorf("tamanho ímpar em UTF-16LE")
	}
	units := make([]uint16, len(payload)/2)
	for i := range units {
		units[i] = binary.LittleEndian.Uint16(payload[i*2:])
	}
	return string(utf16.Decode(units)), nil
}

func marshalStoredValue(root map[string]any, prefix byte, utf16Encoded bool) ([]byte, error) {
	payload, err := json.Marshal(root)
	if err != nil {
		return nil, fmt.Errorf("codificar JSON do Apex: %w", err)
	}
	if utf16Encoded {
		units := utf16.Encode([]rune(string(payload)))
		utf16Payload := make([]byte, len(units)*2)
		for i, unit := range units {
			binary.LittleEndian.PutUint16(utf16Payload[i*2:], unit)
		}
		payload = utf16Payload
	}

	result := make([]byte, 1+len(payload))
	result[0] = prefix
	copy(result[1:], payload)
	return result, nil
}
