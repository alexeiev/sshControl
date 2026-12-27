package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestGetConfigPath(t *testing.T) {
	home := realTempDir(t)
	t.Setenv("HOME", home)
	t.Chdir(home)
	target := realTempDir(t)
	link := filepath.Join(home, "perfil-link")
	if err := os.Symlink(target, link); err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name  string
		value string
		unset bool
		want  string
	}{
		{name: "ausente", unset: true, want: filepath.Join(home, ConfigDirName, ConfigFileName)},
		{name: "vazia", want: filepath.Join(home, ConfigDirName, ConfigFileName)},
		{name: "absoluto", value: target, want: filepath.Join(target, ConfigFileName)},
		{name: "relativo", value: "ambientes/producao", want: filepath.Join(home, "ambientes", "producao", ConfigFileName)},
		{name: "home", value: "~/ambientes/producao", want: filepath.Join(home, "ambientes", "producao", ConfigFileName)},
		{name: "link", value: link, want: filepath.Join(target, ConfigFileName)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("SCCONFIG", tt.value)
			if tt.unset {
				if err := os.Unsetenv("SCCONFIG"); err != nil {
					t.Fatal(err)
				}
			}
			got, err := GetConfigPath()
			if err != nil || got != tt.want {
				t.Fatalf("GetConfigPath() = %q, %v; esperado %q", got, err, tt.want)
			}
		})
	}
}

func TestInitializeConfigDirCreatesSelectedConfig(t *testing.T) {
	for _, custom := range []bool{false, true} {
		name := "padrao"
		if custom {
			name = "SCCONFIG"
		}
		t.Run(name, func(t *testing.T) {
			home := realTempDir(t)
			t.Setenv("HOME", home)
			t.Setenv("SCCONFIG", "")
			defaultPath := filepath.Join(home, ConfigDirName, ConfigFileName)
			profile := filepath.Dir(defaultPath)
			if custom {
				profile = filepath.Join(realTempDir(t), "ambientes", "producao")
				t.Setenv("SCCONFIG", profile)
			}
			want := filepath.Join(profile, ConfigFileName)
			if ConfigExists() {
				t.Fatal("configuração ainda não deveria existir")
			}
			got, err := InitializeConfigDir()
			if err != nil || got != want {
				t.Fatalf("InitializeConfigDir() = %q, %v; esperado %q", got, err, want)
			}
			data, err := os.ReadFile(want)
			if err != nil || string(data) != defaultConfigTemplate {
				t.Fatalf("template não foi criado no arquivo escolhido: %v", err)
			}
			if !ConfigExists() {
				t.Fatal("ConfigExists() não encontrou o arquivo escolhido")
			}
			for _, name := range []string{MCPDirName, MCPRolesDirName} {
				path := filepath.Join(profile, name)
				if info, err := os.Stat(path); err != nil || !info.IsDir() {
					t.Fatalf("diretório esperado %s: %v", path, err)
				}
			}
			cfg, err := LoadConfig(want)
			if err != nil || cfg.SchemaVersion != CurrentSchemaVersion || cfg.Config.MCP.Enabled {
				t.Fatalf("perfil novo = %+v, %v; esperava v1 com MCP desligado", cfg, err)
			}
			if custom {
				if _, err := os.Stat(defaultPath); !os.IsNotExist(err) {
					t.Fatalf("configuração padrão não deveria ter sido criada: %v", err)
				}
			}
		})
	}
}

func TestInitializeConfigDirMigratesAndSavesSelectedConfig(t *testing.T) {
	home := realTempDir(t)
	t.Setenv("HOME", home)
	defaultPath := filepath.Join(home, ConfigDirName, ConfigFileName)
	if err := os.MkdirAll(filepath.Dir(defaultPath), 0755); err != nil {
		t.Fatal(err)
	}
	defaultData := []byte("config: {}\nhosts: []\n")
	if err := os.WriteFile(defaultPath, defaultData, 0600); err != nil {
		t.Fatal(err)
	}
	customDir := realTempDir(t)
	customPath := filepath.Join(customDir, ConfigFileName)
	t.Setenv("SCCONFIG", customDir)
	if ConfigExists() {
		t.Fatal("ConfigExists() não deve usar o arquivo padrão quando SCCONFIG está definida")
	}
	customData := []byte("config:\n  default_user: deploy # conta do time\n  auto_create: true\n  mcp: {enabled: true}\n  users:\n    - name: deploy\n  jump_hosts: []\ncustom: {owner: time}\nhosts: []\n")
	if err := os.WriteFile(customPath, customData, 0600); err != nil {
		t.Fatal(err)
	}
	path, err := InitializeConfigDir()
	if err != nil || path != customPath {
		t.Fatalf("InitializeConfigDir() = %q, %v; esperado %q", path, err, customPath)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.SchemaVersion != CurrentSchemaVersion || !cfg.Config.MCP.Enabled || cfg.Config.DefaultUser != "deploy" || cfg.Config.ProxyPort != 9999 {
		t.Fatalf("migração não preservou dados ou não adicionou opções: %+v", cfg.Config)
	}
	added, err := SaveDiscoveredHosts(path, []Host{{Name: "novo", Host: "10.0.0.1", Port: 22, Tags: []string{"autocreated"}}})
	if err != nil || len(added) != 1 {
		t.Fatalf("host não foi salvo: %v, %v", added, err)
	}
	cfg, err = LoadConfig(customPath)
	if err != nil || cfg.FindHost("novo") == nil {
		t.Fatalf("host não foi salvo na configuração escolhida: %v", err)
	}
	backup, err := os.ReadFile(path + ".v0.bak")
	if err != nil || string(backup) != string(customData) {
		t.Fatalf("backup não contém os bytes originais: %v\n%s", err, backup)
	}
	saved, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(saved), "# conta do time") || !strings.Contains(string(saved), "owner: time") {
		t.Fatalf("gravação não preservou comentário e campo extra: %v\n%s", err, saved)
	}
	data, err := os.ReadFile(defaultPath)
	if err != nil || string(data) != string(defaultData) {
		t.Fatalf("configuração padrão foi alterada: %v", err)
	}
}

func TestSCCONFIGRejectsExistingFile(t *testing.T) {
	for _, name := range []string{ConfigFileName, "producao.yaml"} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, name)
			const data = "config: {}\n"
			if err := os.WriteFile(path, []byte(data), 0600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("SCCONFIG", path)
			if _, err := InitializeConfigDir(); err == nil || !strings.Contains(err.Error(), "diretório") {
				t.Fatalf("esperado diagnóstico de transição para diretório: %v", err)
			}
			found, err := os.ReadFile(path)
			if err != nil || string(found) != data {
				t.Fatalf("arquivo legado foi alterado: %v\n%s", err, found)
			}
			entries, err := os.ReadDir(dir)
			if err != nil || len(entries) != 1 {
				t.Fatalf("o caminho inválido causou escritas: %v, %v", entries, err)
			}
		})
	}
}

func TestSCCONFIGHomePathRequiresHome(t *testing.T) {
	t.Setenv("HOME", "")
	t.Setenv("SCCONFIG", "~/perfil")
	if dir, err := GetConfigDir(); dir != "" || err == nil {
		t.Fatalf("GetConfigDir() = %q, %v; esperava erro sem HOME", dir, err)
	}
}

func realTempDir(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestInitializeConfigDirDoesNotFallbackOnInvalidPath(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	parent := filepath.Join(t.TempDir(), "arquivo")
	if err := os.WriteFile(parent, []byte("não é um diretório"), 0600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SCCONFIG", filepath.Join(parent, "config.yaml"))
	if _, err := InitializeConfigDir(); err == nil {
		t.Fatal("esperado erro para SCCONFIG com caminho inválido")
	}
	if _, err := os.Stat(filepath.Join(home, ConfigDirName)); !os.IsNotExist(err) {
		t.Fatalf("diretório padrão não deveria ter sido criado: %v", err)
	}
}
