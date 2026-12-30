package main

import (
	"encoding/json"
	"testing"
	"unicode/utf16"
)

func TestEnableScreenShareInValue(t *testing.T) {
	input := []byte(`{"_state":{"version":3,"evaluatedExperiments":{"user":{"123":{"assignments":{}}}},"clientOverrides":{}},"_version":0}`)
	value := append([]byte{1}, input...)

	output, err := enableScreenShareInValue(value)
	if err != nil {
		t.Fatalf("enableScreenShareInValue: %v", err)
	}
	if output[0] != value[0] {
		t.Fatalf("prefixo changed: got %d, want %d", output[0], value[0])
	}

	root, _, _, err := parseStoredValue(output)
	if err != nil {
		t.Fatalf("parseStoredValue: %v", err)
	}
	state := root["_state"].(map[string]any)
	override := state["clientOverrides"].(map[string]any)[videoGuardName].(map[string]any)
	if override["variantId"].(json.Number).String() != "0" {
		t.Fatalf("variantId = %v, wanted 0", override["variantId"])
	}
	if override["hashedName"].(json.Number).String() != videoGuardHash {
		t.Fatalf("hashedName = %v, wanted %s", override["hashedName"], videoGuardHash)
	}
}

func TestEnableScreenShareInUTF16Value(t *testing.T) {
	input := []byte(`{"_state":{"clientOverrides":{}},"_version":0}`)
	units := utf16EncodeForTest(input)
	value := append([]byte{1}, units...)

	output, err := enableScreenShareInValue(value)
	if err != nil {
		t.Fatalf("enableScreenShareInValue UTF-16: %v", err)
	}
	root, _, utf16Encoded, err := parseStoredValue(output)
	if err != nil {
		t.Fatalf("parseStoredValue UTF-16: %v", err)
	}
	if !utf16Encoded {
		t.Fatal("codificação UTF-16 não foi preservada")
	}
	state := root["_state"].(map[string]any)
	if _, ok := state["clientOverrides"].(map[string]any)[videoGuardName]; !ok {
		t.Fatal("override não foi gravado no valor UTF-16")
	}
}

func TestScreenSharePermanentStateAndUndo(t *testing.T) {
	input := append([]byte{1}, []byte(`{"_state":{"clientOverrides":{"outro":{"variantId":2}}},"_version":0}`)...)
	enabled, err := enableScreenShareInValue(input)
	if err != nil {
		t.Fatalf("enableScreenShareInValue: %v", err)
	}
	applied, err := isScreenSharePermanentlyEnabled(enabled)
	if err != nil {
		t.Fatalf("isScreenSharePermanentlyEnabled: %v", err)
	}
	if !applied {
		t.Fatal("override permanente não foi detectado")
	}

	disabled, err := disableScreenShareInValue(enabled)
	if err != nil {
		t.Fatalf("disableScreenShareInValue: %v", err)
	}
	applied, err = isScreenSharePermanentlyEnabled(disabled)
	if err != nil {
		t.Fatalf("isScreenSharePermanentlyEnabled após desfazer: %v", err)
	}
	if applied {
		t.Fatal("override permanente continuou presente após desfazer")
	}
	root, _, _, err := parseStoredValue(disabled)
	if err != nil {
		t.Fatalf("parseStoredValue: %v", err)
	}
	overrides := root["_state"].(map[string]any)["clientOverrides"].(map[string]any)
	if _, exists := overrides[videoGuardName]; exists {
		t.Fatal("override do video guard não foi removido")
	}
	if _, exists := overrides["outro"]; !exists {
		t.Fatal("outro override foi removido junto")
	}
}

func utf16EncodeForTest(value []byte) []byte {
	units := utf16.Encode([]rune(string(value)))
	result := make([]byte, len(units)*2)
	for i, unit := range units {
		result[i*2] = byte(unit)
		result[i*2+1] = byte(unit >> 8)
	}
	return result
}
