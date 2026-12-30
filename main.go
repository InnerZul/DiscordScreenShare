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
	menuExit      menuOption = 3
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

	permanentApplied, err := isPermanentOverrideApplied(*dbPath)
	if err != nil {
		return fmt.Errorf("verificar liberação permanente: %w", err)
	}

	option, err := showMenu(os.Stdin, os.Stdout, permanentApplied)
	if err != nil {
		return err
	}

	switch option {
	case menuTemporary:
		fmt.Println("A opção \"Liberar apenas dessa vez\" ainda será implementada.")
		fmt.Println("O Discord continua em execução.")
		return nil
	case menuExit:
		fmt.Println("Aplicação encerrada. O Discord continua em execução.")
		return nil
	case menuPermanent:
		if permanentApplied {
			fmt.Println("A opção \"Desfazer liberação permanente\" será executada.")
		} else {
			fmt.Println("A opção \"Liberar permanente\" será aplicada.")
		}
		fmt.Println("O Discord será encerrado para gravar a configuração no LevelDB.")
		if err := closeDiscordProcesses(processes); err != nil {
			return err
		}
		if permanentApplied {
			return removePermanentOverride(*dbPath)
		}
		return applyPermanentOverride(*dbPath)
	default:
		return fmt.Errorf("opção de menu inválida: %d", option)
	}
}

// showMenu apresenta as opções e aguarda uma escolha válida.
func showMenu(input io.Reader, output io.Writer, permanentApplied bool) (menuOption, error) {
	fmt.Fprintln(output, "Isso vai liberar o botão de compartilhar tela.")
	fmt.Fprintln(output, "\nSelecione uma opção:")
	fmt.Fprintln(output, "1 - Liberar apenas dessa vez")
	secondOption := "2 - Liberar permanente"
	if permanentApplied {
		secondOption = "2 - Desfazer liberação permanente"
	}
	fmt.Fprintln(output, secondOption)
	fmt.Fprintln(output, "S - Sair")

	for {
		fmt.Fprint(output, "Digite 1, 2 ou S: ")
		var choice string
		if _, err := fmt.Fscan(input, &choice); err != nil {
			return 0, fmt.Errorf("ler opção do menu: %w", err)
		}

		switch choice {
		case "1":
			return menuTemporary, nil
		case "2":
			return menuPermanent, nil
		case "S", "s":
			return menuExit, nil
		default:
			fmt.Fprintln(output, "Opção inválida. Digite 1, 2 ou S.")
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
	if err := updatePermanentOverride(dbPath, enableScreenShareInValue); err != nil {
		return err
	}
	fmt.Printf("Override %s salvo com variantId=0 (videoEnabled=true).\n", videoGuardName)
	fmt.Println("Reinicie o Discord para carregar a configuração permanente.")
	return nil
}

func removePermanentOverride(dbPath string) error {
	if err := updatePermanentOverride(dbPath, disableScreenShareInValue); err != nil {
		return err
	}
	fmt.Printf("Override %s removido; liberação permanente desfeita.\n", videoGuardName)
	fmt.Println("Reinicie o Discord para carregar a configuração original.")
	return nil
}

func updatePermanentOverride(dbPath string, update func([]byte) ([]byte, error)) error {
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
	updated, err := update(value)
	if err != nil {
		return err
	}
	if err := db.Put(key, updated, nil); err != nil {
		return fmt.Errorf("gravar override do Apex: %w", err)
	}
	return nil
}

// isPermanentOverrideApplied consulta uma cópia temporária para não precisar
// encerrar o Discord antes de apresentar o menu.
func isPermanentOverrideApplied(dbPath string) (bool, error) {
	tempDir, err := os.MkdirTemp("", "discord-screenshare-leveldb-")
	if err != nil {
		return false, fmt.Errorf("criar cópia temporária do LevelDB: %w", err)
	}
	defer os.RemoveAll(tempDir)

	if err := copyLevelDB(dbPath, tempDir); err != nil {
		return false, err
	}
	db, err := leveldb.OpenFile(tempDir, nil)
	if err != nil {
		return false, fmt.Errorf("abrir cópia temporária do LevelDB: %w", err)
	}
	defer db.Close()

	key, err := findApexStoreKey(db)
	if err != nil {
		return false, err
	}
	value, err := db.Get(key, nil)
	if err != nil {
		return false, fmt.Errorf("ler ApexExperimentStore na cópia temporária: %w", err)
	}
	return isScreenSharePermanentlyEnabled(value)
}

// copyLevelDB copia os arquivos do LevelDB, exceto o LOCK, que pertence ao
// processo em execução e não deve ser copiado para a inspeção.
func copyLevelDB(source, destination string) error {
	entries, err := os.ReadDir(source)
	if err != nil {
		return fmt.Errorf("ler LevelDB %s: %w", source, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || entry.Name() == "LOCK" {
			continue
		}
		if err := copyFile(filepath.Join(source, entry.Name()), filepath.Join(destination, entry.Name())); err != nil {
			return fmt.Errorf("copiar arquivo %s do LevelDB: %w", entry.Name(), err)
		}
	}
	return nil
}

func copyFile(source, destination string) error {
	input, err := os.Open(source)
	if err != nil {
		return err
	}
	defer input.Close()

	output, err := os.Create(destination)
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(output, input)
	closeErr := output.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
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
