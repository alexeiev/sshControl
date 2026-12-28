package mcpruntime

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"syscall"
	"time"

	"github.com/alexeiev/sshControl/internal/profilefile"
	"golang.org/x/sys/unix"
)

const (
	logsDir       = "logs"
	runtimeDir    = "mcp"
	sessionPrefix = "session-"
	recordFile    = "session.json"
	lockFile      = "session.lock"
	logFile       = "session.log"
	readyFile     = "ready"
	stopFile      = "stop"
)

// Info identifica uma instância MCP registrada no perfil.
type Info struct {
	Instance   string    `json:"instance"`
	Version    string    `json:"version"`
	Build      string    `json:"build"`
	Commit     string    `json:"commit"`
	Executable string    `json:"executable"`
	PID        int       `json:"pid"`
	Started    time.Time `json:"started"`
	Active     bool      `json:"-"`
	Ready      bool      `json:"-"`
	LogPath    string    `json:"-"`

	profileDir  string
	sessionName string
}

func openRuntime(profileDir string, create bool) (*os.Root, error) {
	if profileDir == "" {
		return nil, errors.New("diretório do perfil MCP ausente")
	}
	path, err := filepath.Abs(profileDir)
	if err != nil {
		return nil, err
	}
	path, err = filepath.EvalSymlinks(path)
	if err != nil {
		return nil, err
	}
	profile, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = profile.Close() }()
	if create {
		if err := profile.Mkdir(logsDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	logs, err := openPrivateRoot(profile, logsDir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = logs.Close() }()
	if create {
		if err := logs.Mkdir(runtimeDir, 0700); err != nil && !errors.Is(err, os.ErrExist) {
			return nil, err
		}
	}
	return openPrivateRoot(logs, runtimeDir)
}

func openPrivateRoot(parent *os.Root, name string) (*os.Root, error) {
	before, err := parent.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !before.IsDir() || !isPrivate(before) {
		return nil, fmt.Errorf("%s deve ser um diretório privado, sem link simbólico", name)
	}
	child, err := parent.OpenRoot(name)
	if err != nil {
		return nil, err
	}
	current, err := child.Stat(".")
	if err == nil && (!os.SameFile(before, current) || !isPrivate(current)) {
		err = fmt.Errorf("o diretório privado %s foi alterado", name)
	}
	if err != nil {
		_ = child.Close()
		return nil, err
	}
	return child, nil
}

func isPrivate(info os.FileInfo) bool {
	stat, ok := info.Sys().(*syscall.Stat_t)
	return ok && int(stat.Uid) == os.Geteuid() && info.Mode().Perm()&0077 == 0 &&
		(!info.Mode().IsRegular() || stat.Nlink == 1)
}

func openPrivateFile(root *os.Root, name string, flags int) (*os.File, error) {
	// os.Root pode seguir links internos. Openat recusa o link no arquivo
	// enquanto mantém o diretório pai ancorado no descritor do Root.
	dir, err := root.Open(".")
	if err != nil {
		return nil, err
	}
	defer func() { _ = dir.Close() }()
	fd, err := unix.Openat(int(dir.Fd()), name, flags|unix.O_NOFOLLOW|unix.O_NONBLOCK|unix.O_CLOEXEC, 0600)
	if err != nil {
		return nil, &os.PathError{Op: "openat", Path: name, Err: err}
	}
	file := os.NewFile(uintptr(fd), name)
	info, err := file.Stat()
	if err == nil && (!info.Mode().IsRegular() || !isPrivate(info)) {
		err = fmt.Errorf("%s deve ser um arquivo regular privado, sem links", name)
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}

func publishRecord(root *os.Root, info Info) error {
	data, err := json.Marshal(info)
	if err != nil {
		return err
	}
	const temporary = recordFile + ".tmp"
	file, err := openPrivateFile(root, temporary, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if err != nil {
		return err
	}
	if err := profilefile.WriteAndClose(file, data, 0600); err != nil {
		return err
	}
	return root.Rename(temporary, recordFile)
}

func readRecord(root *os.Root) (Info, error) {
	file, err := openPrivateFile(root, recordFile, os.O_RDONLY)
	if err != nil {
		return Info{}, err
	}
	defer func() { _ = file.Close() }()
	var info Info
	if err := json.NewDecoder(io.LimitReader(file, 1024*1024)).Decode(&info); err != nil {
		return Info{}, err
	}
	if info.PID <= 0 || info.Started.IsZero() {
		return Info{}, errors.New("registro MCP inválido")
	}
	info.LogPath = filepath.Join(root.Name(), logFile)
	info.profileDir = filepath.Join(root.Name(), "..", "..", "..")
	info.sessionName = filepath.Base(root.Name())
	return info, nil
}

func presentMarker(root *os.Root, name string) (bool, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || !isPrivate(info) {
		return false, fmt.Errorf("marcador MCP inválido: %s", name)
	}
	return true, nil
}

func writeMarker(root *os.Root, name string) error {
	file, err := openPrivateFile(root, name, os.O_WRONLY|os.O_CREATE|os.O_EXCL)
	if errors.Is(err, os.ErrExist) {
		_, err = presentMarker(root, name)
		return err
	}
	if err != nil {
		return err
	}
	return file.Close()
}

func flock(file *os.File, operation int) error {
	for {
		err := unix.Flock(int(file.Fd()), operation)
		if !errors.Is(err, unix.EINTR) {
			return err
		}
	}
}

// A sondagem usa trava compartilhada para leitores concorrentes identificarem
// corretamente sessões que já liberaram sua trava exclusiva.
func isActive(lock *os.File) (bool, error) {
	err := flock(lock, unix.LOCK_SH|unix.LOCK_NB)
	switch {
	case errors.Is(err, unix.EWOULDBLOCK):
		return true, nil
	case err != nil:
		return false, err
	default:
		return false, flock(lock, unix.LOCK_UN)
	}
}
