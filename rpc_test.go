//go:build windows

package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestParseOverlayToken(t *testing.T) {
	tests := []struct {
		name   string
		data   string
		want   string
		wantOK bool
	}{
		{name: "URL encoded", data: "build_id=x&rpc=6463&rpc_auth_token=c3nSBA6WdF0%3D\x00", want: "c3nSBA6WdF0=", wantOK: true},
		{name: "ampersand terminator", data: "rpc_auth_token=abc%3D&other=value", want: "abc=", wantOK: true},
		{name: "padding before adjacent character", data: "rpc_auth_token=8eVoieVCny4%3DR\x00", want: "8eVoieVCny4=", wantOK: true},
		{name: "missing marker", data: "rpc_auth_token", wantOK: false},
		{name: "empty value", data: "rpc_auth_token=\x00", wantOK: false},
		{name: "invalid escape", data: "rpc_auth_token=abc%ZZ\x00", wantOK: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			got, ok := parseOverlayToken([]byte(test.data))
			if ok != test.wantOK || got != test.want {
				t.Fatalf("parseOverlayToken() = %q, %v; wanted %q, %v", got, ok, test.want, test.wantOK)
			}
		})
	}
}

func TestDispatchTemporaryOverride(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		if request.Method != http.MethodPost {
			t.Errorf("método = %s, wanted POST", request.Method)
		}
		if request.URL.Query().Get("v") != "1" {
			t.Errorf("versão RPC = %q, wanted 1", request.URL.Query().Get("v"))
		}
		if _, exists := request.URL.Query()["client_id"]; exists {
			t.Error("client_id não deve ser enviado para obter os escopos privados")
		}
		if got := request.Header.Get("Origin"); got != discordRPCOrigin {
			t.Errorf("Origin = %q, wanted %q", got, discordRPCOrigin)
		}

		var payload struct {
			Cmd   string `json:"cmd"`
			Nonce string `json:"nonce"`
			Args  struct {
				Token    string `json:"token"`
				Type     string `json:"type"`
				Payloads []struct {
					Type           string `json:"type"`
					ExperimentName string `json:"experimentName"`
					VariantID      int    `json:"variantId"`
				} `json:"payloads"`
			} `json:"args"`
		}
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decodificar payload: %v", err)
			return
		}
		if payload.Cmd != "OVERLAY" || payload.Args.Token != "token-de-teste" || payload.Args.Type != "DISPATCH" {
			t.Errorf("payload RPC inesperado: %+v", payload)
		}
		if len(payload.Args.Payloads) != 1 {
			t.Errorf("payloads = %d, wanted 1", len(payload.Args.Payloads))
		} else {
			action := payload.Args.Payloads[0]
			if action.Type != "APEX_EXPERIMENT_SESSION_OVERRIDE_CREATE" || action.ExperimentName != videoGuardName || action.VariantID != 0 {
				t.Errorf("ação Apex inesperada: %+v", action)
			}
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(writer, `{"cmd":"OVERLAY","data":null,"evt":null,"nonce":%q}`, payload.Nonce)
	}))
	defer server.Close()

	if err := dispatchTemporaryOverrideAt(server.URL+"/rpc?v=1", "token-de-teste"); err != nil {
		t.Fatalf("dispatchTemporaryOverrideAt: %v", err)
	}
}

func TestDispatchTemporaryOverrideReturnsRPCError(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(writer http.ResponseWriter, request *http.Request) {
		var payload map[string]any
		if err := json.NewDecoder(request.Body).Decode(&payload); err != nil {
			t.Errorf("decodificar payload: %v", err)
			return
		}
		writer.Header().Set("Content-Type", "application/json")
		fmt.Fprintf(writer, `{"cmd":"OVERLAY","data":{"code":4006,"message":"Not authenticated or invalid scope"},"evt":"ERROR","nonce":%q}`, payload["nonce"])
	}))
	defer server.Close()

	err := dispatchTemporaryOverrideAt(server.URL+"/rpc?v=1", "token-invalido")
	if err == nil || !strings.Contains(err.Error(), "Not authenticated or invalid scope") {
		t.Fatalf("erro = %v, wanted mensagem do RPC", err)
	}
}
