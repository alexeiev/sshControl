package cmd

import (
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/alexeiev/sshControl/config"
	"github.com/pkg/sftp"
)

// TransferResult armazena o resultado de uma transferência
type TransferResult struct {
	User      string
	Host      string
	Success   bool
	FilePath  string
	BytesSent int64
	Duration  time.Duration
	Error     string
}

// FileTransfer gerencia transferências de arquivos via SFTP
type FileTransfer struct {
	LocalPath      string
	RemotePath     string
	Recursive      bool
	Verbose        bool
	HostKeyOptions HostKeyOptions
	QuietProgress  bool // Agrupa a saída no relatório final, sem linhas de progresso.
}

// ProgressWriter implementa io.Writer para exibir progresso
type ProgressWriter struct {
	Total     int64
	Written   int64
	Filename  string
	Host      string
	StartTime time.Time
	lastPrint time.Time
}

// NewProgressWriter cria um novo ProgressWriter
func NewProgressWriter(filename string, host string, total int64) *ProgressWriter {
	return &ProgressWriter{
		Total:     total,
		Filename:  filename,
		Host:      host,
		StartTime: time.Now(),
		lastPrint: time.Now(),
	}
}

// Write implementa io.Writer e atualiza o progresso
func (pw *ProgressWriter) Write(p []byte) (int, error) {
	n := len(p)
	pw.Written += int64(n)

	// Atualiza a exibição no máximo a cada 100ms para não sobrecarregar o terminal
	if time.Since(pw.lastPrint) >= 100*time.Millisecond || pw.Written >= pw.Total {
		pw.printProgress()
		pw.lastPrint = time.Now()
	}

	return n, nil
}

// printProgress exibe a barra de progresso
func (pw *ProgressWriter) printProgress() {
	percent := float64(pw.Written) / float64(pw.Total) * 100
	if pw.Total == 0 {
		percent = 100
	}

	// Calcula a barra de progresso (20 caracteres)
	barWidth := 20
	filled := int(percent / 100 * float64(barWidth))
	if filled > barWidth {
		filled = barWidth
	}
	bar := strings.Repeat("=", filled)
	if filled < barWidth && filled > 0 {
		bar += ">"
		bar += strings.Repeat(" ", barWidth-filled-1)
	} else if filled < barWidth {
		bar += strings.Repeat(" ", barWidth-filled)
	}

	// Formata os bytes
	writtenStr := formatBytes(pw.Written)
	totalStr := formatBytes(pw.Total)

	// Imprime na mesma linha (usando \r)
	fmt.Printf("\r%s: %s... %3.0f%% [%s] %s/%s", pw.Host, pw.Filename, percent, bar, writtenStr, totalStr)
}

// Finish finaliza a exibição do progresso
func (pw *ProgressWriter) Finish() {
	duration := time.Since(pw.StartTime)
	totalStr := formatBytes(pw.Written)
	// Limpa a linha e exibe resultado final
	fmt.Printf("\r%s: %s (%s em %.1fs)                                    \n", pw.Host, pw.Filename, totalStr, duration.Seconds())
}

// formatBytes formata bytes para exibição legível
func formatBytes(bytes int64) string {
	const (
		KB = 1024
		MB = 1024 * KB
		GB = 1024 * MB
	)

	switch {
	case bytes >= GB:
		return fmt.Sprintf("%.1fGB", float64(bytes)/float64(GB))
	case bytes >= MB:
		return fmt.Sprintf("%.1fMB", float64(bytes)/float64(MB))
	case bytes >= KB:
		return fmt.Sprintf("%.1fKB", float64(bytes)/float64(KB))
	default:
		return fmt.Sprintf("%dB", bytes)
	}
}

// Download baixa um arquivo ou diretório do servidor remoto
func (ft *FileTransfer) Download(sshConn *SSHConnection) error {
	sshConn.debugLog("Iniciando download SFTP")
	sshConn.debugLog("Remoto: %s | Local: %s | Recursivo: %v", ft.RemotePath, ft.LocalPath, ft.Recursive)

	// Cria a configuração SSH
	sshConn.debugLog("Criando configuração SSH...")
	sshConfig, err := sshConn.createSSHConfig()
	if err != nil {
		return fmt.Errorf("erro ao criar configuração SSH: %w", err)
	}

	// Conecta ao host
	client, err := sshConn.dial(sshConfig)
	if err != nil {
		return fmt.Errorf("erro ao conectar: %w", err)
	}
	defer client.Close()

	// Cria cliente SFTP
	sshConn.debugLog("Criando cliente SFTP...")
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return fmt.Errorf("erro ao criar cliente SFTP: %w", err)
	}
	defer sftpClient.Close()
	sshConn.debugLog("Cliente SFTP criado com sucesso")

	// Expande ~ para o diretório home do usuário remoto
	remotePath := expandRemotePath(sftpClient, ft.RemotePath)

	// Verifica se é arquivo ou diretório
	remoteInfo, err := sftpClient.Stat(remotePath)
	if err != nil {
		return fmt.Errorf("erro ao acessar '%s': %w", remotePath, err)
	}

	hostLabel := fmt.Sprintf("%s@%s", sshConn.User, sshConn.Host)

	if remoteInfo.IsDir() {
		if !ft.Recursive {
			return fmt.Errorf("'%s' é um diretório. Use -r para copiar recursivamente", remotePath)
		}
		if err := os.MkdirAll(ft.LocalPath, 0755); err != nil {
			return fmt.Errorf("erro ao criar diretório local: %w", err)
		}
		localRoot, err := os.OpenRoot(ft.LocalPath)
		if err != nil {
			return fmt.Errorf("erro ao abrir diretório de download: %w", err)
		}
		defer func() { _ = localRoot.Close() }()
		return ft.downloadDir(sftpClient, localRoot, remotePath, ".", hostLabel)
	}

	return ft.downloadFile(sftpClient, nil, remotePath, ft.LocalPath, hostLabel)
}

// downloadFile usa caminhos relativos à raiz durante downloads recursivos.
func (ft *FileTransfer) downloadFile(sftpClient *sftp.Client, localRoot *os.Root, remotePath, localPath, hostLabel string) error {
	// Abre arquivo remoto
	remoteFile, err := sftpClient.Open(remotePath)
	if err != nil {
		return fmt.Errorf("erro ao abrir arquivo remoto: %w", err)
	}
	defer remoteFile.Close()

	// Obtém informações do arquivo
	remoteInfo, err := remoteFile.Stat()
	if err != nil {
		return fmt.Errorf("erro ao obter informações do arquivo: %w", err)
	}

	stat, create := os.Stat, os.Create
	if localRoot != nil {
		stat, create = localRoot.Stat, localRoot.Create
	}

	// Determina o caminho local
	destPath := localPath
	localInfo, err := stat(localPath)
	if err == nil && localInfo.IsDir() {
		// Se destino é diretório, usa o mesmo nome do arquivo remoto
		destPath = filepath.Join(localPath, filepath.Base(remotePath))
	} else if os.IsNotExist(err) {
		// Se não existe, verifica se o pai existe
		parentDir := filepath.Dir(localPath)
		if _, err := stat(parentDir); os.IsNotExist(err) {
			return fmt.Errorf("diretório pai '%s' não existe", parentDir)
		}
	}

	// Cria arquivo local
	localFile, err := create(destPath)
	if err != nil {
		return fmt.Errorf("erro ao criar arquivo local: %w", err)
	}
	defer localFile.Close()

	// Copia com progresso
	err = ft.copyWithProgress(localFile, remoteFile, filepath.Base(remotePath), hostLabel, remoteInfo.Size())
	if err != nil {
		return fmt.Errorf("erro ao copiar arquivo: %w", err)
	}

	return nil
}

// downloadDir baixa um diretório recursivamente
func (ft *FileTransfer) downloadDir(sftpClient *sftp.Client, localRoot *os.Root, remotePath, localPath, hostLabel string) error {
	// Lista arquivos do diretório remoto
	entries, err := sftpClient.ReadDir(remotePath)
	if err != nil {
		return fmt.Errorf("erro ao listar diretório remoto: %w", err)
	}

	for _, entry := range entries {
		name := entry.Name()
		if !validDownloadEntryName(name) {
			return fmt.Errorf("nome de entrada SFTP inválido: %q", name)
		}
		remoteEntryPath := path.Join(remotePath, name)
		localEntryPath := filepath.Join(localPath, name)

		if entry.IsDir() {
			if err := localRoot.MkdirAll(localEntryPath, 0755); err != nil {
				return fmt.Errorf("erro ao criar diretório local: %w", err)
			}
			if err := ft.downloadDir(sftpClient, localRoot, remoteEntryPath, localEntryPath, hostLabel); err != nil {
				return err
			}
		} else {
			if err := ft.downloadFile(sftpClient, localRoot, remoteEntryPath, localEntryPath, hostLabel); err != nil {
				return err
			}
		}
	}

	return nil
}

func validDownloadEntryName(name string) bool {
	// Cada entrada é um único componente tanto no servidor SFTP quanto no sistema local.
	return name != "." && filepath.IsLocal(name) && path.Base(name) == name &&
		filepath.Base(name) == name && !strings.ContainsRune(name, 0)
}

// Upload envia um arquivo ou diretório para o servidor remoto
func (ft *FileTransfer) Upload(sshConn *SSHConnection) error {
	sshConn.debugLog("Iniciando upload SFTP")
	sshConn.debugLog("Local: %s | Remoto: %s | Recursivo: %v", ft.LocalPath, ft.RemotePath, ft.Recursive)

	localInfo, err := os.Stat(ft.LocalPath)
	if err != nil {
		return fmt.Errorf("erro ao acessar '%s': %w", ft.LocalPath, err)
	}
	var localRoot *os.Root
	if localInfo.IsDir() {
		if !ft.Recursive {
			return fmt.Errorf("'%s' é um diretório. Use -r para copiar recursivamente", ft.LocalPath)
		}
		// Remove separadores finais para que Lstat identifique também links para diretórios.
		localPath := filepath.Clean(ft.LocalPath)
		sourceInfo, err := os.Lstat(localPath)
		if err != nil {
			return fmt.Errorf("erro ao verificar diretório de upload: %w", err)
		}
		if sourceInfo.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("upload recursivo recusa link simbólico como diretório de origem: %q", localPath)
		}
		localRoot, err = os.OpenRoot(localPath)
		if err != nil {
			return fmt.Errorf("erro ao abrir diretório de upload: %w", err)
		}
		defer func() { _ = localRoot.Close() }()
		rootInfo, err := localRoot.Stat(".")
		if err != nil {
			return fmt.Errorf("erro ao verificar diretório de upload: %w", err)
		}
		if !os.SameFile(localInfo, rootInfo) {
			return fmt.Errorf("diretório de upload mudou antes de ser aberto: %q", localPath)
		}
	}

	// Cria a configuração SSH
	sshConn.debugLog("Criando configuração SSH...")
	sshConfig, err := sshConn.createSSHConfig()
	if err != nil {
		return fmt.Errorf("erro ao criar configuração SSH: %w", err)
	}

	// Conecta ao host
	client, err := sshConn.dial(sshConfig)
	if err != nil {
		return fmt.Errorf("erro ao conectar: %w", err)
	}
	defer client.Close()

	// Cria cliente SFTP
	sshConn.debugLog("Criando cliente SFTP...")
	sftpClient, err := sftp.NewClient(client)
	if err != nil {
		return fmt.Errorf("erro ao criar cliente SFTP: %w", err)
	}
	defer sftpClient.Close()
	sshConn.debugLog("Cliente SFTP criado com sucesso")

	hostLabel := fmt.Sprintf("%s@%s", sshConn.User, sshConn.Host)

	if localRoot != nil {
		return ft.uploadDir(sftpClient, localRoot, ft.RemotePath, hostLabel)
	}

	return ft.uploadFile(sftpClient, nil, ft.LocalPath, ft.RemotePath, hostLabel)
}

// expandRemotePath expande ~ para o diretório home do usuário remoto
// Também detecta e corrige quando o shell local expandiu ~ para o home local
func expandRemotePath(sftpClient *sftp.Client, remotePath string) string {
	// Caso 1: ~ ou ~/ não foi expandido pelo shell (usuário usou aspas)
	if remotePath == "~" || strings.HasPrefix(remotePath, "~/") {
		homeDir, err := sftpClient.Getwd()
		if err != nil {
			homeDir = "."
		}
		if remotePath == "~" {
			return homeDir
		}
		return filepath.Join(homeDir, remotePath[2:])
	}

	// Caso 2: Shell expandiu ~ para o home local - precisamos corrigir
	localHome, err := os.UserHomeDir()
	if err == nil && strings.HasPrefix(remotePath, localHome) {
		// Obtém o home remoto
		remoteHome, err := sftpClient.Getwd()
		if err != nil {
			remoteHome = "."
		}
		// Substitui o home local pelo home remoto
		relativePath := strings.TrimPrefix(remotePath, localHome)
		return filepath.Join(remoteHome, relativePath)
	}

	return remotePath
}

// uploadFile envia um único arquivo
func (ft *FileTransfer) uploadFile(sftpClient *sftp.Client, localRoot *os.Root, localPath, remotePath, hostLabel string) error {
	// Abre arquivo local
	open := os.Open
	if localRoot != nil {
		open = localRoot.Open
	}
	localFile, err := open(localPath)
	if err != nil {
		return fmt.Errorf("erro ao abrir arquivo local: %w", err)
	}
	defer func() { _ = localFile.Close() }()

	// Obtém informações do arquivo
	localInfo, err := localFile.Stat()
	if err != nil {
		return fmt.Errorf("erro ao obter informações do arquivo: %w", err)
	}
	if localRoot != nil && !localInfo.Mode().IsRegular() {
		return fmt.Errorf("upload recursivo aceita somente arquivos regulares e diretórios: %q", localPath)
	}

	// Expande ~ para o diretório home do usuário remoto
	remotePath = expandRemotePath(sftpClient, remotePath)

	// Determina o caminho remoto
	destPath := remotePath
	remoteInfo, err := sftpClient.Stat(remotePath)
	if err == nil && remoteInfo.IsDir() {
		// Se destino é diretório, usa o mesmo nome do arquivo local
		destPath = filepath.Join(remotePath, filepath.Base(localPath))
	}

	// Cria arquivo remoto
	remoteFile, err := sftpClient.Create(destPath)
	if err != nil {
		return fmt.Errorf("erro ao criar arquivo remoto '%s': %w", destPath, err)
	}
	defer remoteFile.Close()

	// Copia com progresso
	err = ft.copyWithProgress(remoteFile, localFile, filepath.Base(localPath), hostLabel, localInfo.Size())
	if err != nil {
		return fmt.Errorf("erro ao copiar arquivo: %w", err)
	}

	return nil
}

func (ft *FileTransfer) copyWithProgress(destination io.Writer, source io.Reader, filename, host string, total int64) error {
	if ft.QuietProgress {
		_, err := io.Copy(destination, source)
		return err
	}
	progress := NewProgressWriter(filename, host, total)
	if _, err := io.Copy(io.MultiWriter(destination, progress), source); err != nil {
		return err
	}
	progress.Finish()
	return nil
}

// uploadDir resolve o destino inicial antes de percorrer a raiz do upload.
func (ft *FileTransfer) uploadDir(sftpClient *sftp.Client, localRoot *os.Root, remotePath, hostLabel string) error {
	// Expande ~ para o diretório home do usuário remoto
	remotePath = expandRemotePath(sftpClient, remotePath)

	// Determina o caminho remoto do diretório
	destPath := remotePath
	remoteInfo, err := sftpClient.Stat(remotePath)
	if err == nil && remoteInfo.IsDir() {
		// Se destino é diretório existente, cria subdiretório com nome do local
		destPath = path.Join(remotePath, filepath.Base(localRoot.Name()))
	}

	return ft.uploadDirContents(sftpClient, localRoot, ".", destPath, hostLabel)
}

// uploadDirContents percorre caminhos locais relativos à raiz já aberta.
func (ft *FileTransfer) uploadDirContents(sftpClient *sftp.Client, localRoot *os.Root, localPath, remotePath, hostLabel string) error {
	// Cria diretório remoto
	if err := sftpClient.MkdirAll(remotePath); err != nil {
		return fmt.Errorf("erro ao criar diretório remoto '%s': %w", remotePath, err)
	}

	// Lista arquivos do diretório local
	dir, err := localRoot.Open(localPath)
	if err != nil {
		return fmt.Errorf("erro ao abrir diretório local: %w", err)
	}
	names, err := dir.Readdirnames(-1)
	_ = dir.Close()
	if err != nil {
		return fmt.Errorf("erro ao listar diretório local: %w", err)
	}
	slices.Sort(names)

	for _, name := range names {
		localEntryPath := filepath.Join(localPath, name)
		remoteEntryPath := path.Join(remotePath, name)
		entry, err := localRoot.Lstat(localEntryPath)
		if err != nil {
			return fmt.Errorf("erro ao verificar entrada local %q: %w", localEntryPath, err)
		}

		if entry.IsDir() {
			if err := ft.uploadDirContents(sftpClient, localRoot, localEntryPath, remoteEntryPath, hostLabel); err != nil {
				return err
			}
		} else {
			if !entry.Mode().IsRegular() {
				return fmt.Errorf("upload recursivo aceita somente arquivos regulares e diretórios: %q", localEntryPath)
			}
			if err := ft.uploadFile(sftpClient, localRoot, localEntryPath, remoteEntryPath, hostLabel); err != nil {
				return err
			}
		}
	}

	return nil
}

// UploadMultiple envia arquivo para múltiplos hosts em paralelo
func (ft *FileTransfer) UploadMultiple(cfg *config.ConfigFile, hostArgs []string, effectiveUser *config.User, jumpHost *config.JumpHost, password string, askPassword bool) []TransferResult {
	// Expande tags e arquivos texto para hosts
	expandedHosts, tagsFound, err := ResolveHostInputs(cfg, hostArgs)
	if err != nil {
		return []TransferResult{
			{
				Host:    "lista",
				Success: false,
				Error:   err.Error(),
			},
		}
	}
	if len(tagsFound) > 0 {
		fmt.Printf("Tags: %s\n", strings.Join(tagsFound, ", "))
	}
	if len(expandedHosts) == 0 {
		return []TransferResult{
			{
				Host:    "lista",
				Success: false,
				Error:   "nenhum host válido especificado",
			},
		}
	}

	PrintOperationHeader(fmt.Sprintf("Enviando %s para %d host(s)", ft.LocalPath, len(expandedHosts)), jumpHost)

	results := make(chan TransferResult, len(expandedHosts))
	var wg sync.WaitGroup

	for _, hostArg := range expandedHosts {
		wg.Add(1)
		go func(hostArg string) {
			defer wg.Done()
			result := ft.uploadToHost(cfg, hostArg, effectiveUser, jumpHost, password)
			results <- result
		}(hostArg)
	}

	// Aguarda todas as goroutines
	go func() {
		wg.Wait()
		close(results)
	}()

	// Coleta resultados
	var allResults []TransferResult
	for result := range results {
		allResults = append(allResults, result)
	}

	return allResults
}

// uploadToHost envia arquivo para um único host
func (ft *FileTransfer) uploadToHost(cfg *config.ConfigFile, hostArg string, effectiveUser *config.User, jumpHost *config.JumpHost, password string) TransferResult {
	startTime := time.Now()

	var hostname string
	var port int
	var sshKeys []string

	username := effectiveUser.Name
	for _, key := range effectiveUser.SSHKeys {
		sshKeys = append(sshKeys, config.ExpandHomePath(key))
	}

	// Primeiro tenta encontrar no config.yaml
	if host := cfg.FindHost(hostArg); host != nil {
		hostname = host.Host
		port = host.Port
	} else {
		// Se não encontrar, tenta parsear como conexão direta
		host, err := parseDirectConnection(hostArg, effectiveUser)
		if err != nil {
			return TransferResult{
				User:    username,
				Host:    hostArg,
				Success: false,
				Error:   fmt.Sprintf("Formato inválido: %v", err),
			}
		}

		if host.parsedUser != "" && host.parsedUser != effectiveUser.Name {
			username = host.parsedUser
			if userFromConfig := cfg.FindUser(username); userFromConfig != nil {
				sshKeys = nil // Limpa chaves anteriores
				for _, key := range userFromConfig.SSHKeys {
					sshKeys = append(sshKeys, config.ExpandHomePath(key))
				}
			} else {
				sshKeys = nil
			}
		}

		hostname = host.hostname
		port = host.port
	}

	// Busca as chaves SSH do jump host
	var jumpHostSSHKeys []string
	if jumpHost != nil {
		jumpHostSSHKeys = cfg.GetJumpHostSSHKeys(jumpHost)
	}

	// Cria a conexão SSH
	sshConn := NewSSHConnection(
		username,
		hostname,
		port,
		sshKeys,
		password,
		jumpHost,
		jumpHostSSHKeys,
		"",    // sem comando
		false, // sem proxy
		"",
		0,
		ft.Verbose,
		ft.HostKeyOptions,
	)
	sshConn.InteractivePasswordAllowed = false

	// Verifica arquivo local
	localInfo, err := os.Stat(ft.LocalPath)
	if err != nil {
		return TransferResult{
			User:    username,
			Host:    hostArg,
			Success: false,
			Error:   fmt.Sprintf("Erro ao acessar arquivo local: %v", err),
		}
	}

	// Executa o upload
	// Cada goroutine tem sua cópia; os resultados são apresentados em conjunto.
	transfer := *ft
	transfer.QuietProgress = true
	err = transfer.Upload(sshConn)
	duration := time.Since(startTime)

	if err != nil {
		return TransferResult{
			User:     username,
			Host:     hostArg,
			Success:  false,
			Error:    err.Error(),
			Duration: duration,
		}
	}

	var bytesSent int64
	if !localInfo.IsDir() {
		bytesSent = localInfo.Size()
	}
	return TransferResult{
		User:      username,
		Host:      hostArg,
		Success:   true,
		FilePath:  ft.LocalPath,
		BytesSent: bytesSent,
		Duration:  duration,
	}
}

// DisplayTransferResults usa o mesmo template dos comandos remotos.
func DisplayTransferResults(results []TransferResult, totalDuration time.Duration) {
	writeTransferResults(os.Stdout, results, totalDuration)
}
