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
	"strings"
	"time"

	"github.com/InnerZul/winproc"
)

const (
	discordRPCEndpoint            = "http://127.0.0.1:6463/rpc?v=1"
	discordRPCOrigin              = "https://discord.com"
	overlayTokenMarker            = "rpc_auth_token="
	overlayRPCCommand             = "OVERLAY"
	overlayDispatchType           = "DISPATCH"
	apexSessionOverrideCreateType = "APEX_EXPERIMENT_SESSION_OVERRIDE_CREATE"
	videoGuardVariantID           = 0
	overlayTokenMaxLength         = 256
	overlayMemoryReadSize         = 512
	rpcResponseMaxBytes           = 1024 * 1024
	rpcRequestTimeout             = 15 * time.Second
)

type overlayRPCRequest struct {
	Cmd   string              `json:"cmd"`
	Nonce string              `json:"nonce"`
	Args  overlayRPCArguments `json:"args"`
}

type overlayRPCArguments struct {
	Token    string                       `json:"token"`
	Type     string                       `json:"type"`
	Payloads []apexSessionOverridePayload `json:"payloads"`
}

type apexSessionOverridePayload struct {
	Type           string `json:"type"`
	ExperimentName string `json:"experimentName"`
	VariantID      int    `json:"variantId"`
}

type overlayRPCResponse struct {
	Command string          `json:"cmd"`
	Data    json.RawMessage `json:"data"`
	Event   string          `json:"evt"`
	Nonce   string          `json:"nonce"`
}

type rpcErrorPayload struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

func releaseScreenShareTemporary(processes []*winproc.Process) error {
	overlayTokens, err := findOverlayTokens(processes)
	if err != nil {
		return fmt.Errorf("localizar token temporário do Discord RPC: %w", err)
	}
	if len(overlayTokens) == 0 {
		return fmt.Errorf("token temporário do Discord RPC não encontrado nos renderers")
	}
	return dispatchFirstAvailableOverlayToken(overlayTokens)
}

func dispatchFirstAvailableOverlayToken(overlayTokens []string) error {
	var dispatchErrors []error
	for _, overlayToken := range overlayTokens {
		if err := dispatchTemporaryOverride(overlayToken); err != nil {
			dispatchErrors = append(dispatchErrors, err)
			continue
		}
		printTemporaryOverrideSuccess()
		return nil
	}
	return fmt.Errorf("não foi possível aplicar o override temporário: %w", errors.Join(dispatchErrors...))
}

func printTemporaryOverrideSuccess() {
	fmt.Printf("Override temporário %s aplicado no processo em execução (variantId=0).\n", videoGuardName)
	fmt.Println("O LevelDB permanente não foi alterado; o Discord continua em execução.")
}

func findOverlayTokens(processes []*winproc.Process) ([]string, error) {
	candidates := rendererProcessesWithVoiceModule(processes)
	if len(candidates) == 0 {
		candidates = processes
	}

	seenTokens := make(map[string]bool)
	var overlayTokens []string
	var scanErrors []error
	for _, discordProcess := range candidates {
		processTokens, processErr := readOverlayTokens(discordProcess)
		for _, overlayToken := range processTokens {
			if seenTokens[overlayToken] {
				continue
			}
			seenTokens[overlayToken] = true
			overlayTokens = append(overlayTokens, overlayToken)
		}
		if processErr != nil {
			scanErrors = append(scanErrors, fmt.Errorf("PID %d: %w", discordProcess.PID(), processErr))
		}
	}
	if len(overlayTokens) == 0 && len(scanErrors) > 0 {
		return nil, errors.Join(scanErrors...)
	}
	return overlayTokens, nil
}

func rendererProcessesWithVoiceModule(processes []*winproc.Process) []*winproc.Process {
	candidates := make([]*winproc.Process, 0, len(processes))
	for _, discordProcess := range processes {
		if hasDiscordVoiceModule(discordProcess) {
			candidates = append(candidates, discordProcess)
		}
	}
	return candidates
}

func hasDiscordVoiceModule(discordProcess *winproc.Process) bool {
	_, err := discordProcess.Modules().FindByName("discord_voice.node")
	return err == nil
}

func readOverlayTokens(discordProcess *winproc.Process) ([]string, error) {
	addresses, err := discordProcess.Memory().FindAll([]byte(overlayTokenMarker))
	if err != nil {
		return nil, err
	}

	var overlayTokens []string
	var readErrors []error
	for _, address := range addresses {
		memory, err := discordProcess.Memory().ReadBytes(address, overlayMemoryReadSize)
		if err != nil {
			readErrors = append(readErrors, fmt.Errorf("endereço %s: %w", address, err))
			continue
		}
		if overlayToken, ok := parseOverlayToken(memory); ok {
			overlayTokens = append(overlayTokens, overlayToken)
		}
	}
	if len(readErrors) > 0 {
		return overlayTokens, errors.Join(readErrors...)
	}
	return overlayTokens, nil
}

func parseOverlayToken(memory []byte) (string, bool) {
	markerIndex := bytes.Index(memory, []byte(overlayTokenMarker))
	if markerIndex < 0 {
		return "", false
	}
	tokenStart := markerIndex + len(overlayTokenMarker)
	tokenEnd := findOverlayTokenEnd(memory, tokenStart)
	if tokenEnd == tokenStart {
		return "", false
	}

	decodedToken, err := url.QueryUnescape(string(memory[tokenStart:tokenEnd]))
	if err != nil || decodedToken == "" {
		return "", false
	}
	return trimOverlayTokenPadding(decodedToken), true
}

func trimOverlayTokenPadding(token string) string {
	if paddingIndex := strings.IndexByte(token, '='); paddingIndex >= 0 {
		return token[:paddingIndex+1]
	}
	return token
}

func findOverlayTokenEnd(memory []byte, tokenStart int) int {
	tokenEnd := tokenStart
	for tokenEnd < len(memory) && tokenEnd-tokenStart < overlayTokenMaxLength {
		if isOverlayTokenTerminator(memory[tokenEnd]) {
			break
		}
		tokenEnd++
	}
	return tokenEnd
}

func isOverlayTokenTerminator(value byte) bool {
	switch value {
	case 0, '&', ' ', '\t', '\r', '\n':
		return true
	default:
		return false
	}
}

func dispatchTemporaryOverride(overlayToken string) error {
	return dispatchTemporaryOverrideAt(discordRPCEndpoint, overlayToken)
}

func dispatchTemporaryOverrideAt(rpcEndpoint, overlayToken string) error {
	requestPayload := overlayRPCRequest{
		Cmd:   overlayRPCCommand,
		Nonce: newOverlayRequestNonce(),
		Args: overlayRPCArguments{
			Token: overlayToken,
			Type:  overlayDispatchType,
			Payloads: []apexSessionOverridePayload{
				{
					Type:           apexSessionOverrideCreateType,
					ExperimentName: videoGuardName,
					VariantID:      videoGuardVariantID,
				},
			},
		},
	}
	requestBody, err := json.Marshal(requestPayload)
	if err != nil {
		return fmt.Errorf("codificar requisição RPC: %w", err)
	}

	httpRequest, err := http.NewRequest(http.MethodPost, rpcEndpoint, bytes.NewReader(requestBody))
	if err != nil {
		return fmt.Errorf("criar requisição RPC: %w", err)
	}
	httpRequest.Header.Set("Content-Type", "application/json")
	httpRequest.Header.Set("Origin", discordRPCOrigin)

	httpClient := &http.Client{Timeout: rpcRequestTimeout}
	httpResponse, err := httpClient.Do(httpRequest)
	if err != nil {
		return fmt.Errorf("chamar Discord RPC: %w", err)
	}
	defer httpResponse.Body.Close()
	responseBody, err := io.ReadAll(io.LimitReader(httpResponse.Body, rpcResponseMaxBytes))
	if err != nil {
		return fmt.Errorf("ler resposta do Discord RPC: %w", err)
	}
	if httpResponse.StatusCode != http.StatusOK {
		return fmt.Errorf("Discord RPC respondeu HTTP %d: %s", httpResponse.StatusCode, string(responseBody))
	}

	var rpcReply overlayRPCResponse
	if err := json.Unmarshal(responseBody, &rpcReply); err != nil {
		return fmt.Errorf("decodificar resposta do Discord RPC: %w", err)
	}
	if rpcReply.Command != overlayRPCCommand || rpcReply.Nonce != requestPayload.Nonce {
		return fmt.Errorf("resposta RPC inesperada: cmd=%q nonce=%q", rpcReply.Command, rpcReply.Nonce)
	}
	if rpcReply.Event == "ERROR" || hasRPCError(rpcReply.Data) {
		return fmt.Errorf("Discord RPC recusou OVERLAY: %s", formatRPCError(rpcReply.Data))
	}
	return nil
}

func newOverlayRequestNonce() string {
	return fmt.Sprintf("discord-screenshare-%d", time.Now().UnixNano())
}

func hasRPCError(data json.RawMessage) bool {
	errorPayload, err := decodeRPCErrorPayload(data)
	return err == nil && errorPayload.Code != 0
}

func formatRPCError(data json.RawMessage) string {
	errorPayload, err := decodeRPCErrorPayload(data)
	if err != nil || errorPayload.Message == "" {
		return string(data)
	}
	return fmt.Sprintf("código %d: %s", errorPayload.Code, errorPayload.Message)
}

func decodeRPCErrorPayload(data json.RawMessage) (rpcErrorPayload, error) {
	if len(data) == 0 || bytes.Equal(data, []byte("null")) {
		return rpcErrorPayload{}, nil
	}
	var errorPayload rpcErrorPayload
	if err := json.Unmarshal(data, &errorPayload); err != nil {
		return rpcErrorPayload{}, err
	}
	return errorPayload, nil
}
