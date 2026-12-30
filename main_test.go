//go:build windows

package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestShowMenuPermanentOption(t *testing.T) {
	var output bytes.Buffer
	option, err := showMenu(strings.NewReader("2\n"), &output)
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

func TestShowMenuRejectsInvalidOption(t *testing.T) {
	var output bytes.Buffer
	option, err := showMenu(strings.NewReader("3\n1\n"), &output)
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
