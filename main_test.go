//go:build windows

package main

import (
	"bytes"
	"strings"
	"testing"

	"github.com/syndtr/goleveldb/leveldb"
)

func TestShowMenuPermanentOption(t *testing.T) {
	var output bytes.Buffer
	option, err := showMenu(strings.NewReader("2\n"), &output, false)
	if err != nil {
		t.Fatalf("showMenu: %v", err)
	}
	if option != menuPermanent {
		t.Fatalf("opção = %v, wanted %v", option, menuPermanent)
	}
	if !strings.Contains(output.String(), "Isso vai liberar o botão de compartilhar tela.") {
		t.Fatal("descrição não foi exibida")
	}
	if !strings.Contains(output.String(), "2 - Liberar permanente") {
		t.Fatal("opção permanente não foi exibida")
	}
}

func TestShowMenuUndoOption(t *testing.T) {
	var output bytes.Buffer
	option, err := showMenu(strings.NewReader("2\n"), &output, true)
	if err != nil {
		t.Fatalf("showMenu: %v", err)
	}
	if option != menuPermanent {
		t.Fatalf("opção = %v, wanted %v", option, menuPermanent)
	}
	if !strings.Contains(output.String(), "2 - Desfazer liberação permanente") {
		t.Fatal("opção de desfazer não foi exibida")
	}
}

func TestShowMenuRejectsInvalidOption(t *testing.T) {
	var output bytes.Buffer
	option, err := showMenu(strings.NewReader("3\n1\n"), &output, false)
	if err != nil {
		t.Fatalf("showMenu: %v", err)
	}
	if option != menuTemporary {
		t.Fatalf("opção = %v, wanted %v", option, menuTemporary)
	}
	if !strings.Contains(output.String(), "Opção inválida") {
		t.Fatal("mensagem de opção inválida não foi exibida")
	}
}

func TestShowMenuExitOption(t *testing.T) {
	for _, input := range []string{"S\n", "s\n"} {
		var output bytes.Buffer
		option, err := showMenu(strings.NewReader(input), &output, false)
		if err != nil {
			t.Fatalf("showMenu com entrada %q: %v", input, err)
		}
		if option != menuExit {
			t.Fatalf("opção com entrada %q = %v, wanted %v", input, option, menuExit)
		}
		if !strings.Contains(output.String(), "S - Sair") {
			t.Fatal("opção Sair não foi exibida")
		}
	}
}

func TestIsPermanentOverrideApplied(t *testing.T) {
	dbPath := t.TempDir()
	initial := append([]byte{1}, []byte(`{"_state":{"clientOverrides":{}},"_version":0}`)...)
	writeTestApexValue(t, dbPath, initial)

	applied, err := isPermanentOverrideApplied(dbPath)
	if err != nil {
		t.Fatalf("isPermanentOverrideApplied sem override: %v", err)
	}
	if applied {
		t.Fatal("override ficou marcado como aplicado sem override")
	}

	enabled, err := enableScreenShareInValue(initial)
	if err != nil {
		t.Fatalf("enableScreenShareInValue: %v", err)
	}
	writeTestApexValue(t, dbPath, enabled)

	applied, err = isPermanentOverrideApplied(dbPath)
	if err != nil {
		t.Fatalf("isPermanentOverrideApplied com override: %v", err)
	}
	if !applied {
		t.Fatal("override permanente não foi detectado")
	}
}

func TestPermanentOverrideLifecycle(t *testing.T) {
	dbPath := t.TempDir()
	initial := append([]byte{1}, []byte(`{"_state":{"clientOverrides":{}},"_version":0}`)...)
	writeTestApexValue(t, dbPath, initial)

	if err := applyPermanentOverride(dbPath); err != nil {
		t.Fatalf("applyPermanentOverride: %v", err)
	}
	applied, err := isPermanentOverrideApplied(dbPath)
	if err != nil {
		t.Fatalf("isPermanentOverrideApplied após liberar: %v", err)
	}
	if !applied {
		t.Fatal("liberação permanente não foi gravada")
	}

	if err := removePermanentOverride(dbPath); err != nil {
		t.Fatalf("removePermanentOverride: %v", err)
	}
	applied, err = isPermanentOverrideApplied(dbPath)
	if err != nil {
		t.Fatalf("isPermanentOverrideApplied após desfazer: %v", err)
	}
	if applied {
		t.Fatal("liberação permanente não foi removida")
	}
}

func writeTestApexValue(t *testing.T, dbPath string, value []byte) {
	t.Helper()
	db, err := leveldb.OpenFile(dbPath, nil)
	if err != nil {
		t.Fatalf("abrir LevelDB de teste: %v", err)
	}
	if err := db.Put([]byte(preferredApexKey), value, nil); err != nil {
		db.Close()
		t.Fatalf("gravar Apex de teste: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("fechar LevelDB de teste: %v", err)
	}
}
