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
	apexStoreName             = "ApexExperimentStore"
	videoGuardName            = "2026-08-video-guard"
	videoGuardHash            = "3022613762"
	videoGuardVariantIDString = "0"
	preferredApexKey          = "_https://discord.com\x00\x01ApexExperimentStore"
	apexStateKey              = "_state"
	apexClientOverridesKey    = "clientOverrides"
)

func findApexStoreKey(levelDB *leveldb.DB) ([]byte, error) {
	preferredKey := []byte(preferredApexKey)
	if _, err := levelDB.Get(preferredKey, nil); err == nil {
		return preferredKey, nil
	} else if err != leveldb.ErrNotFound {
		return nil, fmt.Errorf("ler chave preferida do Apex: %w", err)
	}

	iterator := levelDB.NewIterator(nil, nil)
	defer iterator.Release()

	var matchingKeys [][]byte
	for iterator.Next() {
		candidateKey := append([]byte(nil), iterator.Key()...)
		if isApexExperimentStoreKey(candidateKey) {
			matchingKeys = append(matchingKeys, candidateKey)
		}
	}
	if err := iterator.Error(); err != nil {
		return nil, fmt.Errorf("procurar ApexExperimentStore: %w", err)
	}
	if len(matchingKeys) == 0 {
		return nil, fmt.Errorf("ApexExperimentStore não encontrado no LevelDB")
	}
	if len(matchingKeys) > 1 {
		return nil, fmt.Errorf("mais de um ApexExperimentStore encontrado; informe o LevelDB correto")
	}
	return matchingKeys[0], nil
}

func isApexExperimentStoreKey(key []byte) bool {
	lowerKey := bytes.ToLower(key)
	return bytes.Contains(lowerKey, []byte("discord")) && bytes.Contains(key, []byte(apexStoreName))
}

func enableScreenShareInValue(encodedValue []byte) ([]byte, error) {
	apexRoot, encodingPrefix, usesUTF16LE, err := parseStoredValue(encodedValue)
	if err != nil {
		return nil, err
	}
	apexState, clientOverrides, err := apexStateAndClientOverrides(apexRoot)
	if err != nil {
		return nil, err
	}

	clientOverrides[videoGuardName] = map[string]any{
		"hashedName":              json.Number(videoGuardHash),
		"variantId":               json.Number(videoGuardVariantIDString),
		"isOverride":              true,
		"isAppLaunch":             false,
		"exposureTrackingEnabled": false,
	}
	apexState[apexClientOverridesKey] = clientOverrides

	return marshalStoredValue(apexRoot, encodingPrefix, usesUTF16LE)
}

func isScreenSharePermanentlyEnabled(encodedValue []byte) (bool, error) {
	apexRoot, _, _, err := parseStoredValue(encodedValue)
	if err != nil {
		return false, err
	}
	_, clientOverrides, err := apexStateAndClientOverrides(apexRoot)
	if err != nil {
		return false, err
	}

	rawVideoGuardOverride, exists := clientOverrides[videoGuardName]
	if !exists {
		return false, nil
	}
	videoGuardOverride, ok := rawVideoGuardOverride.(map[string]any)
	if !ok {
		return false, fmt.Errorf("override %s inválido: %T", videoGuardName, rawVideoGuardOverride)
	}
	variantID, ok := videoGuardOverride["variantId"].(json.Number)
	if !ok {
		return false, fmt.Errorf("variantId do override %s inválido: %T", videoGuardName, videoGuardOverride["variantId"])
	}
	return variantID.String() == videoGuardVariantIDString, nil
}

func disableScreenShareInValue(encodedValue []byte) ([]byte, error) {
	apexRoot, encodingPrefix, usesUTF16LE, err := parseStoredValue(encodedValue)
	if err != nil {
		return nil, err
	}
	apexState, clientOverrides, err := apexStateAndClientOverrides(apexRoot)
	if err != nil {
		return nil, err
	}
	if _, exists := clientOverrides[videoGuardName]; !exists {
		return encodedValue, nil
	}

	delete(clientOverrides, videoGuardName)
	apexState[apexClientOverridesKey] = clientOverrides
	return marshalStoredValue(apexRoot, encodingPrefix, usesUTF16LE)
}

func apexStateAndClientOverrides(apexRoot map[string]any) (map[string]any, map[string]any, error) {
	apexState, ok := apexRoot[apexStateKey].(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("_state inválido no ApexExperimentStore")
	}

	rawClientOverrides, exists := apexState[apexClientOverridesKey]
	if !exists || rawClientOverrides == nil {
		return apexState, make(map[string]any), nil
	}
	clientOverrides, ok := rawClientOverrides.(map[string]any)
	if !ok {
		return nil, nil, fmt.Errorf("clientOverrides inválido: %T", rawClientOverrides)
	}
	return apexState, clientOverrides, nil
}

func parseStoredValue(encodedValue []byte) (map[string]any, byte, bool, error) {
	if len(encodedValue) < 2 {
		return nil, 0, false, fmt.Errorf("valor do Apex vazio ou truncado")
	}

	encodingPrefix := encodedValue[0]
	jsonPayload := encodedValue[1:]
	var apexRoot map[string]any
	if err := decodeJSON(jsonPayload, &apexRoot); err == nil {
		return apexRoot, encodingPrefix, false, nil
	}

	decodedText, err := decodeUTF16LE(jsonPayload)
	if err != nil {
		return nil, 0, false, fmt.Errorf("decodificar valor do Apex: %w", err)
	}
	if err := decodeJSON([]byte(decodedText), &apexRoot); err != nil {
		return nil, 0, false, fmt.Errorf("JSON inválido no ApexExperimentStore: %w", err)
	}
	return apexRoot, encodingPrefix, true, nil
}

func decodeJSON(jsonPayload []byte, apexRoot *map[string]any) error {
	decoder := json.NewDecoder(bytes.NewReader(jsonPayload))
	decoder.UseNumber()
	return decoder.Decode(apexRoot)
}

func decodeUTF16LE(encodedPayload []byte) (string, error) {
	if len(encodedPayload)%2 != 0 {
		return "", fmt.Errorf("tamanho ímpar em UTF-16LE")
	}
	utf16Units := make([]uint16, len(encodedPayload)/2)
	for index := range utf16Units {
		utf16Units[index] = binary.LittleEndian.Uint16(encodedPayload[index*2:])
	}
	return string(utf16.Decode(utf16Units)), nil
}

func marshalStoredValue(apexRoot map[string]any, encodingPrefix byte, usesUTF16LE bool) ([]byte, error) {
	jsonPayload, err := json.Marshal(apexRoot)
	if err != nil {
		return nil, fmt.Errorf("codificar JSON do Apex: %w", err)
	}
	if usesUTF16LE {
		jsonPayload = encodeUTF16LE(jsonPayload)
	}

	encodedValue := make([]byte, 1+len(jsonPayload))
	encodedValue[0] = encodingPrefix
	copy(encodedValue[1:], jsonPayload)
	return encodedValue, nil
}

func encodeUTF16LE(jsonPayload []byte) []byte {
	utf16Units := utf16.Encode([]rune(string(jsonPayload)))
	encodedPayload := make([]byte, len(utf16Units)*2)
	for index, utf16Unit := range utf16Units {
		binary.LittleEndian.PutUint16(encodedPayload[index*2:], utf16Unit)
	}
	return encodedPayload
}
