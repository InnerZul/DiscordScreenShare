//go:build windows

package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"time"

	"github.com/InnerZul/winproc"
)

const (
	discordRPCEndpoint = "http://127.0.0.1:6463/rpc?v=1"
	discordRPCOrigin   = "https://discord.com"
	overlayTokenMarker = "rpc_auth_token="
)

type overlayRPCResponse struct {
	Cmd   string          `json:"cmd"`
	Data  json.RawMessage `json:"data"`
	Evt   string          `json:"evt"`
	Nonce string          `json:"nonce"`
}

// releaseScreenShareTemporary cria um override de sessão no renderer em
// execução. Ele não grava no LevelDB e termina quando o Discord é encerrado.
func releaseScreenShareTemporary(processes []*winproc.Process) error {
	tokens, err := findOverlayTokens(processes)
	if err != nil {
		return fmt.Errorf("localizar token temporário do Discord RPC: %w", err)
	}
	if len(tokens) == 0 {
		return fmt.Errorf("token temporário do Discord RPC não encontrado nos renderers")
	}

	var dispatchErrors []error
	for _, token := range tokens {
		if err := dispatchTemporaryOverride(token); err != nil {
			dispatchErrors = append(dispatchErrors, err)
			continue
		}
		fmt.Printf("Override temporário %s aplicado no processo em execução (variantId=0).\n", videoGuardName)
		fmt.Println("O LevelDB permanente não foi alterado; o Discord continua em execução.")
		return nil
	}

	return fmt.Errorf("não foi possível aplicar o override temporário: %w", errors.Join(dispatchErrors...))
}

// findOverlayTokens procura a URL temporária do overlay nos renderers. O token
// é gerado pelo próprio Discord a cada inicialização e é necessário para o
// comando OVERLAY, que permite despachar a ação Apex de sessão.
func findOverlayTokens(processes []*winproc.Process) ([]string, error) {
	candidates := make([]*winproc.Process, 0, len(processes))
	for _, process := range processes {
		if _, err := process.Modules().FindByName("discord_voice.node"); err == nil {
			candidates = append(candidates, process)
		}
	}
	if len(candidates) == 0 {
		// Alguns builds não expõem o módulo pelo EnumProcessModules. Nesse
		// caso, a busca em todos os processos ainda é segura e restritiva.
		candidates = processes
	}

	seen := make(map[string]bool)
	tokens := make([]string, 0)
	var scanErrors []error
	for _, process := range candidates {
		addresses, err := process.Memory().FindAll([]byte(overlayTokenMarker))
		if err != nil {
			scanErrors = append(scanErrors, fmt.Errorf("PID %d: %w", process.PID(), err))
			continue
		}
		for _, address := range addresses {
			data, err := process.Memory().ReadBytes(address, 512)
			if err != nil {
				scanErrors = append(scanErrors, fmt.Errorf("PID %d, endereço %s: %w", process.PID(), address, err))
				continue
			}
			token, ok := parseOverlayToken(data)
			if !ok || seen[token] {
				continue
			}
			seen[token] = true
			tokens = append(tokens, token)
		}
	}
	if len(tokens) == 0 && len(scanErrors) > 0 {
		return nil, errors.Join(scanErrors...)
	}
	return tokens, nil
}

// parseOverlayToken extrai e decodifica o valor de rpc_auth_token de uma
// região de memória. A URL pode terminar em &, NUL ou outro byte de controle.
func parseOverlayToken(data []byte) (string, bool) {
	index := bytes.Index(data, []byte(overlayTokenMarker))
	if index < 0 {
		return "", false
	}
	start := index + len(overlayTokenMarker)
	end := start
	for end < len(data) && end-start < 256 {
		value := data[end]
		if value == 0 || value == '&' || value == ' ' || value == '\t' || value == '\r' || value == '\n' {
			break
		}
		end++
	}
	if end == start {
		return "", false
	}
	token, err := url.QueryUnescape(string(data[start:end]))
	if err != nil || token == "" {
		return "", false
	}
	return token, true
}

func dispatchTemporaryOverride(token string) error {
	return dispatchTemporaryOverrideAt(discordRPCEndpoint, token)
}

func dispatchTemporaryOverrideAt(endpoint, token string) error {
	nonce := fmt.Sprintf("discord-screenshare-%d", time.Now().UnixNano())
	payload := map[string]any{
		"cmd":   "OVERLAY",
		"nonce": nonce,
		"args": map[string]any{
			"token": token,
			"type":  "DISPATCH",
			"payloads": []map[string]any{
				{
					"type":           "APEX_EXPERIMENT_SESSION_OVERRIDE_CREATE",
					"experimentName": videoGuardName,
					"variantId":      0,
				},
			},
		},
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return fmt.Errorf("codificar requisição RPC: %w", err)
	}

	request, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("criar requisição RPC: %w", err)
	}
	// Sem client_id, o Discord concede os escopos privados a uma origin
	// controlada por ele. O token OVERLAY valida a conexão individualmente.
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Origin", discordRPCOrigin)

	client := &http.Client{Timeout: 15 * time.Second}
	response, err := client.Do(request)
	if err != nil {
		return fmt.Errorf("chamar Discord RPC: %w", err)
	}
	defer response.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(response.Body, 1024*1024))
	if err != nil {
		return fmt.Errorf("ler resposta do Discord RPC: %w", err)
	}
	if response.StatusCode != http.StatusOK {
		return fmt.Errorf("Discord RPC respondeu HTTP %d: %s", response.StatusCode, string(responseBody))
	}

	var reply overlayRPCResponse
	if err := json.Unmarshal(responseBody, &reply); err != nil {
		return fmt.Errorf("decodificar resposta do Discord RPC: %w", err)
	}
	if reply.Cmd != "OVERLAY" || reply.Nonce != nonce {
		return fmt.Errorf("resposta RPC inesperada: cmd=%q nonce=%q", reply.Cmd, reply.Nonce)
	}
	if reply.Evt == "ERROR" || hasRPCError(reply.Data) {
		return fmt.Errorf("Discord RPC recusou OVERLAY: %s", rpcErrorMessage(reply.Data))
	}
	return nil
}

func hasRPCError(data json.RawMessage) bool {
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return false
	}
	var payload struct {
		Code int `json:"code"`
	}
	if err := json.Unmarshal(data, &payload); err != nil {
		return false
	}
	return payload.Code != 0
}

func rpcErrorMessage(data json.RawMessage) string {
	var payload struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
	}
	if err := json.Unmarshal(data, &payload); err != nil || payload.Message == "" {
		return string(data)
	}
	return fmt.Sprintf("código %d: %s", payload.Code, payload.Message)
}
