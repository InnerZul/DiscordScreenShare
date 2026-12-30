//go:build windows

package main

import (
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/InnerZul/winproc"
	"github.com/syndtr/goleveldb/leveldb"
)

var terminateProcessProc = syscall.NewLazyDLL("kernel32.dll").NewProc("TerminateProcess")

type menuOption int

const (
	menuTemporary menuOption = 1
	menuPermanent menuOption = 2
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "erro:", err)
		os.Exit(1)
	}
}

func run() error {
	dbPath := flag.String("db", defaultDBPath(), "caminho do LevelDB local do Discord")
	flag.Parse()

	processes, err := findDiscordProcesses()
	if err != nil {
		return err
	}

	option, err := showMenu(os.Stdin, os.Stdout)
	if err != nil {
		return err
	}

	switch option {
	case menuTemporary:
		fmt.Println("A opção \"Liberar apenas dessa vez\" ainda será implementada.")
		fmt.Println("O Discord continua em execução.")
		return nil
	case menuPermanent:
		fmt.Println("A opção \"Liberar permanente\" será aplicada agora.")
		fmt.Println("O Discord será encerrado para gravar a configuração no LevelDB.")
		if err := closeDiscordProcesses(processes); err != nil {
			return err
		}
		return applyPermanentOverride(*dbPath)
	default:
		return fmt.Errorf("opção de menu inválida: %d", option)
	}
}

// showMenu apresenta as opções e aguarda uma escolha válida.
func showMenu(input io.Reader, output io.Writer) (menuOption, error) {
	fmt.Fprintln(output, "Isso vai liberar o botão de compartilhar tela.")
	fmt.Fprintln(output, "\nSelecione uma opção:")
	fmt.Fprintln(output, "1 - Liberar apenas dessa vez")
	fmt.Fprintln(output, "2 - Liberar permanente")

	for {
		fmt.Fprint(output, "Digite 1 ou 2: ")
		var choice string
		if _, err := fmt.Fscan(input, &choice); err != nil {
			return 0, fmt.Errorf("ler opção do menu: %w", err)
		}

		switch choice {
		case "1":
			return menuTemporary, nil
		case "2":
			return menuPermanent, nil
		default:
			fmt.Fprintln(output, "Opção inválida. Digite 1 ou 2.")
		}
	}
}

// findDiscordProcesses exige que o Discord esteja em execução na inicialização.
func findDiscordProcesses() ([]*winproc.Process, error) {
	processes, err := winproc.Processes().FindByName("Discord.exe")
	if err != nil {
		return nil, fmt.Errorf("localizar Discord com winproc: %w", err)
	}
	if len(processes) == 0 {
		return nil, fmt.Errorf("Discord não está em execução. Inicie o Discord antes de iniciar a aplicação.")
	}

	for _, process := range processes {
		fmt.Printf("Discord.exe encontrado: PID %d\n", process.PID())
	}
	return processes, nil
}

func applyPermanentOverride(dbPath string) error {
	db, err := leveldb.OpenFile(dbPath, nil)
	if err != nil {
		return fmt.Errorf("abrir LevelDB %s (feche o Discord): %w", dbPath, err)
	}
	defer db.Close()

	key, err := findApexStoreKey(db)
	if err != nil {
		return err
	}
	value, err := db.Get(key, nil)
	if err != nil {
		return fmt.Errorf("ler ApexExperimentStore: %w", err)
	}
	updated, err := enableScreenShareInValue(value)
	if err != nil {
		return err
	}
	if err := db.Put(key, updated, nil); err != nil {
		return fmt.Errorf("gravar override do Apex: %w", err)
	}

	fmt.Printf("Override %s salvo com variantId=0 (videoEnabled=true).\n", videoGuardName)
	fmt.Println("Reinicie o Discord para carregar a configuração permanente.")
	return nil
}

func defaultDBPath() string {
	appData := os.Getenv("APPDATA")
	if appData == "" {
		if configDir, err := os.UserConfigDir(); err == nil {
			appData = configDir
		}
	}
	return filepath.Join(appData, "Discord", "Local Storage", "leveldb")
}

func closeDiscordProcesses(processes []*winproc.Process) error {
	for _, process := range processes {
		if err := terminate(process.PID()); err != nil {
			return fmt.Errorf("encerrar PID %d: %w", process.PID(), err)
		}
	}
	for _, process := range processes {
		if err := waitForExit(process, 10*time.Second); err != nil {
			return err
		}
	}
	return nil
}

func terminate(pid int) error {
	handle, err := syscall.OpenProcess(0x0001, false, uint32(pid)) // PROCESS_TERMINATE
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(handle)

	result, _, callErr := terminateProcessProc.Call(uintptr(handle), 1)
	if result == 0 {
		return callErr
	}
	return nil
}

func waitForExit(process *winproc.Process, timeout time.Duration) error {
	deadline := time.Now().Add(timeout)
	for {
		running, err := process.IsRunning()
		if err != nil {
			return fmt.Errorf("verificar PID %d: %w", process.PID(), err)
		}
		if !running {
			return nil
		}
		if time.Now().After(deadline) {
			return fmt.Errorf("timeout aguardando o Discord encerrar (PID %d)", process.PID())
		}
		time.Sleep(100 * time.Millisecond)
	}
}
