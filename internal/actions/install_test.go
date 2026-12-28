package actions

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

const testInstallID = "linux.health"
const testInstalledAction = "mcp/" + testInstallID + ".yaml"

func TestInstallDefinitionWritesOnlyPrivateAction(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	path, err := InstallDefinition(dir, []byte(minimalAction))
	if err != nil || path != filepath.Join(dir, testInstalledAction) {
		t.Fatalf("instalação = %q, %v", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.Mode().IsRegular() || info.Mode().Perm() != 0600 {
		t.Fatalf("modo do arquivo instalado = %v", info.Mode())
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != minimalAction {
		t.Fatalf("conteúdo instalado = %q, %v", data, err)
	}
	roles, err := os.ReadDir(filepath.Join(dir, "mcp_roles"))
	if err != nil {
		t.Fatal(err)
	}
	for _, role := range roles {
		if filepath.Ext(role.Name()) == ".yaml" && role.Name() != "openshift-prod.yaml" {
			t.Fatalf("instalação criou vínculo ou aprovação: %q", role.Name())
		}
	}
	catalog, err := Discover(dir)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := catalog.Find(testInstallID); err != nil {
		t.Fatal(err)
	}
}

func TestInstallDefinitionValidatesBeforeTouchingProfile(t *testing.T) {
	dir := t.TempDir()
	path, err := InstallDefinition(dir, []byte(minimalAction+"campo_desconhecido: 1\n"))
	if err == nil || !strings.Contains(err.Error(), "definição da action inválida") || path != "" {
		t.Fatalf("instalação inválida = %q, %v", path, err)
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 0 {
		t.Fatalf("instalação inválida modificou perfil: %v, %v", files, err)
	}
}

func TestInstallDefinitionRejectsIDAndPathCollisions(t *testing.T) {
	for _, tc := range []struct {
		file, content, want string
	}{
		{testInstalledAction, "arquivo local anterior", "já existe"},
		{"mcp/autor-anterior.yml", minimalAction, "já presente"},
		{"mcp/autor-anterior.yaml", minimalAction + "campo_desconhecido: 1\n", "já presente"},
	} {
		t.Run(tc.file, func(t *testing.T) {
			dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
			writeProfileFile(t, dir, tc.file, tc.content)
			if path, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || path != "" || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("instalação em colisão = %q, %v; esperava %q", path, err, tc.want)
			}
			data, err := os.ReadFile(filepath.Join(dir, tc.file))
			if err != nil || string(data) != tc.content {
				t.Fatalf("arquivo local alterado: %q, %v", data, err)
			}
			if tc.file != testInstalledAction {
				if _, err := os.Lstat(filepath.Join(dir, testInstalledAction)); !errors.Is(err, os.ErrNotExist) {
					t.Fatalf("instalação criou segundo arquivo: %v", err)
				}
			}
		})
	}
}

func TestInstallDefinitionRejectsSymbolicLinks(t *testing.T) {
	t.Run("pasta mcp", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "mcp_roles"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "mcp")); err != nil {
			t.Fatal(err)
		}
		if path, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || path != "" || !strings.Contains(err.Error(), "sem link simbólico") {
			t.Fatalf("instalação via symlink = %q, %v", path, err)
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("instalação escreveu fora do perfil: %v, %v", entries, err)
		}
	})
	t.Run("pasta mcp_roles", func(t *testing.T) {
		dir := t.TempDir()
		outside := t.TempDir()
		if err := os.Mkdir(filepath.Join(dir, "mcp"), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, "mcp_roles")); err != nil {
			t.Fatal(err)
		}
		if path, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || path != "" || !strings.Contains(err.Error(), "sem link simbólico") {
			t.Fatalf("instalação com vínculos via symlink = %q, %v", path, err)
		}
		entries, err := os.ReadDir(outside)
		if err != nil || len(entries) != 0 {
			t.Fatalf("instalação criou arquivos no destino de mcp_roles: %v, %v", entries, err)
		}
	})
	t.Run("arquivo de destino", func(t *testing.T) {
		dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
		outside := filepath.Join(t.TempDir(), "origem")
		if err := os.WriteFile(outside, []byte("preservar"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(outside, filepath.Join(dir, testInstalledAction)); err != nil {
			t.Fatal(err)
		}
		if path, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || path != "" || !strings.Contains(err.Error(), "já existe") {
			t.Fatalf("instalação com destino symlink = %q, %v", path, err)
		}
		data, err := os.ReadFile(outside)
		if err != nil || string(data) != "preservar" {
			t.Fatalf("instalação alterou destino do link: %q, %v", data, err)
		}
	})
}

func TestInstallDefinitionRejectsResidualApproval(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	writeProfileFile(t, dir, "mcp_roles/linux-fleet.yaml", "host: alpha\n")
	path, err := InstallDefinition(dir, []byte(minimalAction))
	if err != nil {
		t.Fatal(err)
	}
	resolved := resolveTestAction(t, dir, testInstallID)
	if err := Enable(dir, resolved, true); err != nil {
		t.Fatal(err)
	}
	approval, err := os.ReadFile(approvalPath(dir))
	if err != nil {
		t.Fatal(err)
	}
	backup := filepath.Join(dir, "linux.health.yaml.bak")
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}

	if installed, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || installed != "" ||
		!strings.Contains(err.Error(), "sc ai action disable linux.health") {
		t.Fatalf("instalação com aprovação anterior = %q, %v", installed, err)
	}
	after, err := os.ReadFile(approvalPath(dir))
	if err != nil || !bytes.Equal(after, approval) {
		t.Fatalf("aprovação anterior foi alterada: %q, %v", after, err)
	}
	if removed, err := Disable(dir, testInstallID); err != nil || !removed {
		t.Fatalf("revogação = %v, %v", removed, err)
	}
	if err := os.Rename(backup, path); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallDefinition(dir, []byte(minimalAction)); err == nil || !strings.Contains(err.Error(), "fora de mcp/") {
		t.Fatalf("instalação com cópia local desabilitada: %v", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != minimalAction {
		t.Fatalf("cópia local alterada: %q, %v", got, err)
	}
	if err := os.Rename(path, backup); err != nil {
		t.Fatal(err)
	}
	if _, err := InstallDefinition(dir, []byte(minimalAction)); err != nil {
		t.Fatal(err)
	}
	approvals, err := ReadApprovals(dir)
	if err != nil || len(approvals) != 0 {
		t.Fatalf("instalação criou uma aprovação: %+v, %v", approvals, err)
	}
}

func TestConcurrentInstallDefinitionPublishesOnlyOneCompleteAction(t *testing.T) {
	dir := newTestProfile(t, "host: alpha\nvalues: {context: prod}\n")
	results := make(chan string, 5)
	var pending sync.WaitGroup
	for i := range cap(results) {
		content := minimalAction + fmt.Sprintf("# submissão %d\n", i)
		pending.Go(func() {
			if _, err := InstallDefinition(dir, []byte(content)); err == nil {
				results <- content
			} else if !strings.Contains(err.Error(), "já presente") {
				t.Error(err)
			}
		})
	}
	pending.Wait()
	if len(results) != 1 {
		t.Fatalf("instalações com sucesso = %d; esperava uma", len(results))
	}
	winner := <-results
	onDisk, err := os.ReadFile(filepath.Join(dir, testInstalledAction))
	if err != nil || string(onDisk) != winner {
		t.Fatalf("arquivo instalado = %q, %v; esperava %q", onDisk, err, winner)
	}
	entries, err := os.ReadDir(filepath.Join(dir, "mcp"))
	if err != nil || len(entries) != 2 {
		t.Fatalf("conteúdo do catálogo após instalar = %v, %v", entries, err)
	}
}
