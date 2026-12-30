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

const (
	processTerminateAccess  = 0x0001
	levelDBLockFileName     = "LOCK"
	processExitTimeout      = 10 * time.Second
	processExitPollInterval = 100 * time.Millisecond
)

var terminateProcessFunction = syscall.NewLazyDLL("kernel32.dll").NewProc("TerminateProcess")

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
	levelDBPath := flag.String("db", defaultDBPath(), "caminho do LevelDB local do Discord")
	flag.Parse()

	discordProcesses, err := findDiscordProcesses()
	if err != nil {
		return err
	}

	permanentOverrideApplied, err := isPermanentOverrideApplied(*levelDBPath)
	if err != nil {
		return fmt.Errorf("verificar liberação permanente: %w", err)
	}

	selectedOption, err := showMenu(os.Stdin, os.Stdout, permanentOverrideApplied)
	if err != nil {
		return err
	}

	switch selectedOption {
	case menuTemporary:
		return releaseScreenShareTemporary(discordProcesses)
	case menuExit:
		fmt.Println("Aplicação encerrada. O Discord continua em execução.")
		return nil
	case menuPermanent:
		return changePermanentOverride(*levelDBPath, discordProcesses, permanentOverrideApplied)
	default:
		return fmt.Errorf("opção de menu inválida: %d", selectedOption)
	}
}

func changePermanentOverride(levelDBPath string, discordProcesses []*winproc.Process, permanentOverrideApplied bool) error {
	printPermanentOverrideAction(permanentOverrideApplied)
	fmt.Println("O Discord será encerrado para gravar a configuração no LevelDB.")
	if err := closeDiscordProcesses(discordProcesses); err != nil {
		return err
	}
	if permanentOverrideApplied {
		return removePermanentOverride(levelDBPath)
	}
	return applyPermanentOverride(levelDBPath)
}

func printPermanentOverrideAction(permanentOverrideApplied bool) {
	if permanentOverrideApplied {
		fmt.Println("A opção \"Desfazer liberação permanente\" será executada.")
		return
	}
	fmt.Println("A opção \"Liberar permanente\" será aplicada.")
}

func showMenu(input io.Reader, output io.Writer, permanentOverrideApplied bool) (menuOption, error) {
	printMenuOptions(output, permanentOverrideApplied)
	return readMenuOption(input, output)
}

func printMenuOptions(output io.Writer, permanentOverrideApplied bool) {
	fmt.Fprintln(output, "Isso vai liberar o botão de compartilhar tela.")
	fmt.Fprintln(output, "\nSelecione uma opção:")
	fmt.Fprintln(output, "1 - Liberar apenas dessa vez")
	fmt.Fprintln(output, permanentMenuOptionLabel(permanentOverrideApplied))
	fmt.Fprintln(output, "S - Sair")
}

func permanentMenuOptionLabel(permanentOverrideApplied bool) string {
	if permanentOverrideApplied {
		return "2 - Desfazer liberação permanente"
	}
	return "2 - Liberar permanente"
}

func readMenuOption(input io.Reader, output io.Writer) (menuOption, error) {
	for {
		fmt.Fprint(output, "Digite 1, 2 ou S: ")
		var menuChoice string
		if _, err := fmt.Fscan(input, &menuChoice); err != nil {
			return 0, fmt.Errorf("ler opção do menu: %w", err)
		}

		switch menuChoice {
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

func findDiscordProcesses() ([]*winproc.Process, error) {
	discordProcesses, err := winproc.Processes().FindByName("Discord.exe")
	if err != nil {
		return nil, fmt.Errorf("localizar Discord com winproc: %w", err)
	}
	if len(discordProcesses) == 0 {
		return nil, fmt.Errorf("Discord não está em execução. Inicie o Discord antes de iniciar a aplicação.")
	}

	for _, discordProcess := range discordProcesses {
		fmt.Printf("Discord.exe encontrado: PID %d\n", discordProcess.PID())
	}
	return discordProcesses, nil
}

func applyPermanentOverride(levelDBPath string) error {
	if err := updatePermanentOverride(levelDBPath, enableScreenShareInValue); err != nil {
		return err
	}
	fmt.Printf("Override %s salvo com variantId=0 (videoEnabled=true).\n", videoGuardName)
	fmt.Println("Reinicie o Discord para carregar a configuração permanente.")
	return nil
}

func removePermanentOverride(levelDBPath string) error {
	if err := updatePermanentOverride(levelDBPath, disableScreenShareInValue); err != nil {
		return err
	}
	fmt.Printf("Override %s removido; liberação permanente desfeita.\n", videoGuardName)
	fmt.Println("Reinicie o Discord para carregar a configuração original.")
	return nil
}

func updatePermanentOverride(levelDBPath string, updateValue func([]byte) ([]byte, error)) error {
	levelDB, err := leveldb.OpenFile(levelDBPath, nil)
	if err != nil {
		return fmt.Errorf("abrir LevelDB %s (feche o Discord): %w", levelDBPath, err)
	}
	defer levelDB.Close()

	apexStoreKey, err := findApexStoreKey(levelDB)
	if err != nil {
		return err
	}
	storedValue, err := levelDB.Get(apexStoreKey, nil)
	if err != nil {
		return fmt.Errorf("ler ApexExperimentStore: %w", err)
	}
	updatedValue, err := updateValue(storedValue)
	if err != nil {
		return err
	}
	if err := levelDB.Put(apexStoreKey, updatedValue, nil); err != nil {
		return fmt.Errorf("gravar override do Apex: %w", err)
	}
	return nil
}

func isPermanentOverrideApplied(levelDBPath string) (bool, error) {
	temporaryLevelDBDir, err := os.MkdirTemp("", "discord-screenshare-leveldb-")
	if err != nil {
		return false, fmt.Errorf("criar cópia temporária do LevelDB: %w", err)
	}
	defer os.RemoveAll(temporaryLevelDBDir)

	if err := copyLevelDB(levelDBPath, temporaryLevelDBDir); err != nil {
		return false, err
	}
	temporaryLevelDB, err := leveldb.OpenFile(temporaryLevelDBDir, nil)
	if err != nil {
		return false, fmt.Errorf("abrir cópia temporária do LevelDB: %w", err)
	}
	defer temporaryLevelDB.Close()

	apexStoreKey, err := findApexStoreKey(temporaryLevelDB)
	if err != nil {
		return false, err
	}
	storedValue, err := temporaryLevelDB.Get(apexStoreKey, nil)
	if err != nil {
		return false, fmt.Errorf("ler ApexExperimentStore na cópia temporária: %w", err)
	}
	return isScreenSharePermanentlyEnabled(storedValue)
}

func copyLevelDB(sourceLevelDBDir, destinationLevelDBDir string) error {
	directoryEntries, err := os.ReadDir(sourceLevelDBDir)
	if err != nil {
		return fmt.Errorf("ler LevelDB %s: %w", sourceLevelDBDir, err)
	}
	for _, directoryEntry := range directoryEntries {
		if directoryEntry.IsDir() || directoryEntry.Name() == levelDBLockFileName {
			continue
		}
		sourceFilePath := filepath.Join(sourceLevelDBDir, directoryEntry.Name())
		destinationFilePath := filepath.Join(destinationLevelDBDir, directoryEntry.Name())
		if err := copyFile(sourceFilePath, destinationFilePath); err != nil {
			return fmt.Errorf("copiar arquivo %s do LevelDB: %w", directoryEntry.Name(), err)
		}
	}
	return nil
}

func copyFile(sourceFilePath, destinationFilePath string) error {
	sourceFile, err := os.Open(sourceFilePath)
	if err != nil {
		return err
	}
	defer sourceFile.Close()

	destinationFile, err := os.Create(destinationFilePath)
	if err != nil {
		return err
	}
	_, copyError := io.Copy(destinationFile, sourceFile)
	closeError := destinationFile.Close()
	if copyError != nil {
		return copyError
	}
	return closeError
}

func defaultDBPath() string {
	appDataDirectory := os.Getenv("APPDATA")
	if appDataDirectory == "" {
		if userConfigDirectory, err := os.UserConfigDir(); err == nil {
			appDataDirectory = userConfigDirectory
		}
	}
	return filepath.Join(appDataDirectory, "Discord", "Local Storage", "leveldb")
}

func closeDiscordProcesses(discordProcesses []*winproc.Process) error {
	for _, discordProcess := range discordProcesses {
		if err := terminate(discordProcess.PID()); err != nil {
			return fmt.Errorf("encerrar PID %d: %w", discordProcess.PID(), err)
		}
	}
	for _, discordProcess := range discordProcesses {
		if err := waitForExit(discordProcess, processExitTimeout); err != nil {
			return err
		}
	}
	return nil
}

func terminate(pid int) error {
	processHandle, err := syscall.OpenProcess(processTerminateAccess, false, uint32(pid))
	if err != nil {
		return err
	}
	defer syscall.CloseHandle(processHandle)

	terminationResult, _, callError := terminateProcessFunction.Call(uintptr(processHandle), 1)
	if terminationResult == 0 {
		return callError
	}
	return nil
}

func waitForExit(discordProcess *winproc.Process, timeout time.Duration) error {
	exitDeadline := time.Now().Add(timeout)
	for {
		processRunning, err := discordProcess.IsRunning()
		if err != nil {
			return fmt.Errorf("verificar PID %d: %w", discordProcess.PID(), err)
		}
		if !processRunning {
			return nil
		}
		if time.Now().After(exitDeadline) {
			return fmt.Errorf("timeout aguardando o Discord encerrar (PID %d)", discordProcess.PID())
		}
		time.Sleep(processExitPollInterval)
	}
}
