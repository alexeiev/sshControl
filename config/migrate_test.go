package config

import (
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"testing"
)

func TestMigrateConfigJumpHostFields(t *testing.T) {
	t.Parallel()

	tests := []struct {
		name   string
		config string
	}{
		{
			name: "campo ausente recebe o default do template",
			config: `config:
  default_user: ubuntu
  jump_hosts:
    - name: main-jump
      host: 10.0.0.1
      user: ubuntu
      port: 22
hosts: []
`,
		},
		{
			name: "campo numérico gravado como \"\" é corrigido",
			config: `config:
  default_user: ubuntu
  jump_hosts:
    - name: main-jump
      host: 10.0.0.1
      user: ubuntu
      port: 22
      local_port_socks: ""
hosts: []
`,
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "config.yaml")
			if err := os.WriteFile(path, []byte(tt.config), 0644); err != nil {
				t.Fatalf("falha ao criar config: %v", err)
			}

			if err := MigrateConfig(path); err != nil {
				t.Fatalf("MigrateConfig retornou erro: %v", err)
			}

			cfg, err := LoadConfig(path)
			if err != nil {
				data, _ := os.ReadFile(path)
				t.Fatalf("LoadConfig após migração retornou erro: %v\n%s", err, data)
			}
			if got := cfg.Config.JumpHosts[0].LocalPortSOCKS; got != 4000 {
				t.Fatalf("LocalPortSOCKS = %d, want 4000", got)
			}
		})
	}
}

func TestMigrateConfigKeepsUserValues(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	content := `config:
  default_user: ubuntu
  jump_hosts:
    - name: main-jump
      host: 10.0.0.1
      user: ubuntu
      port: 22
      local_port_socks: 5000
hosts:
  - name: web
    host: 10.0.0.2
    port: 22
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("falha ao criar config: %v", err)
	}

	if err := MigrateConfig(path); err != nil {
		t.Fatalf("MigrateConfig retornou erro: %v", err)
	}

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig retornou erro: %v", err)
	}
	if got := cfg.Config.JumpHosts[0].LocalPortSOCKS; got != 5000 {
		t.Fatalf("LocalPortSOCKS = %d, want 5000 (valor do usuário)", got)
	}

	// Campos de texto/lista continuam recebendo valores vazios
	data, _ := os.ReadFile(path)
	if !strings.Contains(string(data), "tags: []") {
		t.Fatalf("esperado 'tags: []' adicionado ao host:\n%s", data)
	}
}

func TestMigrateConfigJumpHostRoutes(t *testing.T) {
	t.Parallel()

	path := filepath.Join(t.TempDir(), "config.yaml")
	content := `config:
  default_user: ubuntu
  jump_hosts:
    - name: sem-rotas
      host: 10.0.0.1
      user: ubuntu
      port: 22
      local_port_socks: 4000
    - name: rotas-parciais
      host: 10.0.0.2
      user: ubuntu
      port: 22
      local_port_socks: 4001
      routes:
        gateway: 192.168.1.36
    - name: com-rotas
      host: 10.0.0.3
      user: ubuntu
      port: 22
      local_port_socks: 4002
      routes:
        gateway: 192.168.1.36
        networks: [10.0.0.0/8]
hosts: []
`
	if err := os.WriteFile(path, []byte(content), 0644); err != nil {
		t.Fatalf("falha ao criar config: %v", err)
	}

	if err := MigrateConfig(path); err != nil {
		t.Fatalf("MigrateConfig retornou erro: %v", err)
	}
	migrated, _ := os.ReadFile(path)

	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatalf("LoadConfig retornou erro: %v\n%s", err, migrated)
	}

	jumps := cfg.Config.JumpHosts
	if jumps[0].Routes == nil || jumps[0].Routes.Gateway != "" || len(jumps[0].Routes.Networks) != 0 || jumps[0].HasRoutes() {
		t.Fatalf("sem-rotas: routes = %+v, want gateway/networks vazios\n%s", jumps[0].Routes, migrated)
	}
	if jumps[1].Routes.Gateway != "192.168.1.36" || len(jumps[1].Routes.Networks) != 0 {
		t.Fatalf("rotas-parciais: routes = %+v, want gateway mantido e networks vazio", jumps[1].Routes)
	}
	if !jumps[2].HasRoutes() || jumps[2].Routes.Networks[0] != "10.0.0.0/8" {
		t.Fatalf("com-rotas: routes = %+v, want valores do usuário mantidos", jumps[2].Routes)
	}

	// Migração é idempotente: uma segunda execução não altera o arquivo
	if err := MigrateConfig(path); err != nil {
		t.Fatalf("segunda MigrateConfig retornou erro: %v", err)
	}
	again, _ := os.ReadFile(path)
	if string(again) != string(migrated) {
		t.Fatalf("segunda migração alterou o arquivo:\n--- antes\n%s\n--- depois\n%s", migrated, again)
	}
}

func TestMigrationPreservesInheritedValuesAndBackup(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	const legacy = `# inventário local
defaults: &defaults
  auto_create: true
  mcp: &mcp
    enabled: true
  jump_hosts:
    - <<: {name: jump, host: jump.example.org, port: 2222, local_port_socks: ""}
config:
  <<: *defaults
inventory: &inventory
  - name: web # descrição do host
    host: web.example.org
    port: ""
    custom: keep
hosts: *inventory
extension: *mcp
`
	writeFixture(t, path, legacy)
	if err := os.Chmod(path, 0640); err != nil {
		t.Fatal(err)
	}
	writeFixture(t, path+".v0.bak", "backup anterior")
	if err := MigrateConfig(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil || cfg.SchemaVersion != CurrentSchemaVersion || !cfg.Config.MCP.Enabled || !cfg.Config.AutoCreate {
		t.Fatalf("configuração migrada = %+v, %v", cfg, err)
	}
	jump := cfg.Config.JumpHosts[0]
	if jump.Port != 2222 || jump.LocalPortSOCKS != 4000 || cfg.FindHost("web").Port != 22 {
		t.Fatalf("portas após migração: salto %+v, host %+v", jump, cfg.FindHost("web"))
	}
	migrated := readFixture(t, path)
	for _, want := range []string{"# inventário local", "# descrição do host", "custom: keep", "extension: *mcp", "<<: *defaults"} {
		if !strings.Contains(migrated, want) {
			t.Fatalf("conteúdo %q perdido na migração:\n%s", want, migrated)
		}
	}
	if err := MigrateConfig(path); err != nil || readFixture(t, path) != migrated {
		t.Fatalf("a segunda migração alterou o arquivo: %v", err)
	}
	if readFixture(t, path+".v0.bak") != "backup anterior" || readFixture(t, path+".v0.bak.1") != legacy {
		t.Fatal("a migração deve criar um backup novo com os bytes originais")
	}
	for path, perm := range map[string]os.FileMode{path: 0640, path + ".v0.bak.1": 0600} {
		info, err := os.Stat(path)
		if err != nil || info.Mode().Perm() != perm {
			t.Fatalf("permissão de %s = %v, %v; esperava %o", path, info, err, perm)
		}
	}
}

func TestMigrationDoesNotAddSampleInventory(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	writeFixture(t, path, "config: null\nhosts: null\n")
	if err := MigrateConfig(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil || cfg.SchemaVersion != CurrentSchemaVersion || cfg.Config.MCP.Enabled ||
		len(cfg.Config.User) != 0 || len(cfg.Config.JumpHosts) != 0 || len(cfg.Hosts) != 0 {
		t.Fatalf("migração do perfil vazio = %+v, %v", cfg, err)
	}
	text := readFixture(t, path)
	if !strings.Contains(text, "enabled: false") || !strings.Contains(text, "hosts: null") {
		t.Fatalf("a migração deve registrar o default MCP e preservar o inventário vazio:\n%s", text)
	}
}

func TestMigrationPreservesValuesWithReusedAnchorNames(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	const legacy = `pool: &pool [{name: app, host: &host a.example.org}]
other: &host b.example.org
hosts: *pool
`
	writeFixture(t, path, legacy)
	if err := MigrateConfig(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil || len(cfg.Hosts) != 1 || cfg.Hosts[0].Host != "a.example.org" {
		t.Fatalf("o endereço mudou na migração: %+v, %v", cfg, err)
	}
	if !strings.Contains(readFixture(t, path), "other: &host b.example.org") {
		t.Fatal("a migração alterou a âncora do campo extra")
	}
}

func TestCurrentConfigDefaultsPortWithoutRewriting(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	const data = `schema_version: 1
config:
  jump_hosts:
    - {name: jump-default, host: jump.example.org}
    - {name: jump-explicit, host: jump.example.org, port: 2222}
hosts:
  - {name: app-default, host: app.example.org}
  - {name: app-explicit, host: app.example.org, port: 0}
`
	writeFixture(t, path, data)
	if err := MigrateConfig(path); err != nil {
		t.Fatal(err)
	}
	cfg, err := LoadConfig(path)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.Hosts[0].Port != 22 || cfg.Hosts[1].Port != 0 || cfg.Config.JumpHosts[0].Port != 22 || cfg.Config.JumpHosts[1].Port != 2222 {
		t.Fatalf("portas efetivas: hosts %+v, saltos %+v", cfg.Hosts, cfg.Config.JumpHosts)
	}
	if readFixture(t, path) != data {
		t.Fatal("a leitura de um arquivo v1 não deve regravá-lo")
	}
}

func TestInvalidConfigIsPreserved(t *testing.T) {
	tests := []struct {
		name string
		yaml string
		want string
	}{
		{"versão futura", "schema_version: 2\nconfig: {}\n", "Atualize o sc"},
		{"versão futura herdada", "ext: &defaults {schema_version: 2}\n<<: *defaults\n", "Atualize o sc"},
		{"versão em texto", "schema_version: '1'\nconfig: {}\n", "schema_version"},
		{"versão nula", "schema_version: null\nconfig: {}\n", "schema_version"},
		{"zero explícito", "schema_version: 0\nconfig: {}\n", "schema_version"},
		{"bloco MCP nulo", "config: {mcp: null}\n", "config.mcp"},
		{"booleano nulo", "config: {mcp: {enabled: null}}\n", "config.mcp.enabled"},
		{"booleano em texto", "schema_version: 1\nconfig: {mcp: {enabled: 'true'}}\n", "config.mcp.enabled"},
		{"v1 tipada inválida", "schema_version: 1\nhosts: [{port: wrong}]\n", "wrong"},
		{"documento múltiplo", "config: {}\n---\nhosts: []\n", "único documento"},
		{"campo extra duplicado", "config: {}\nextra: {value: 1, value: 2}\n", "value"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, ConfigFileName)
			writeFixture(t, path, test.yaml)
			t.Setenv("SCCONFIG", dir)
			_, readErr := LoadConfig(path)
			_, initErr := InitializeConfigDir()
			_, appendErr := SaveDiscoveredHosts(path, []Host{{Name: "added"}})
			saveErr := (&ConfigFile{}).SaveConfig(path)
			for _, err := range []error{readErr, initErr, appendErr, saveErr} {
				if err == nil || !strings.Contains(err.Error(), test.want) {
					t.Fatalf("esperado diagnóstico contendo %q, recebido %v", test.want, err)
				}
			}
			if readFixture(t, path) != test.yaml {
				t.Fatal("arquivo inválido foi alterado")
			}
			for _, name := range []string{ConfigFileName + ".v0.bak", "." + ConfigFileName + ".lock", MCPDirName, MCPRolesDirName} {
				if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
					t.Fatalf("%s foi criado em perfil inválido: %v", name, err)
				}
			}
		})
	}
}

func TestMigrationFailureLeavesOriginal(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	const legacy = "config: {}\n# porta inválida\nhosts: [{name: app, port: wrong}]\n"
	writeFixture(t, path, legacy)
	if err := MigrateConfig(path); err == nil || !strings.Contains(err.Error(), "wrong") {
		t.Fatalf("esperado erro ao validar o candidato migrado, recebido %v", err)
	}
	if readFixture(t, path) != legacy {
		t.Fatal("o original foi alterado apesar do erro")
	}
	if _, err := os.Stat(path + ".v0.bak"); !os.IsNotExist(err) {
		t.Fatalf("backup foi criado antes de validar o candidato: %v", err)
	}
}

func TestMigrationAndAppendKeepConfigSymlink(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	target := filepath.Join(t.TempDir(), "inventario.yaml")
	writeFixture(t, target, "config: {auto_create: true}\nhosts: []\n")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if err := MigrateConfig(path); err != nil {
		t.Fatal(err)
	}
	added, err := SaveDiscoveredHosts(path, []Host{{Name: "web", Host: "web.example.org", Port: 22}})
	if err != nil || len(added) != 1 {
		t.Fatalf("append via link = %v, %v", added, err)
	}
	link, err := os.Readlink(path)
	if err != nil || link != target {
		t.Fatalf("link de configuração = %q, %v; esperava %q", link, err, target)
	}
	if !strings.Contains(readFixture(t, target), "name: web") {
		t.Fatal("o arquivo de destino não recebeu o host")
	}
}

func TestConcurrentDiscoveredHostsPreserveLatestConfig(t *testing.T) {
	t.Parallel()
	path := filepath.Join(t.TempDir(), ConfigFileName)
	const original = `schema_version: 1
config: {auto_create: true, mcp: {enabled: true}}
hosts: [{name: existing, host: server, port: 22, note: keep}] # inventário
extension: {owner: ops}
`
	writeFixture(t, path, original)
	const workers = 8
	var wg sync.WaitGroup
	for i := 0; i < workers; i++ {
		wg.Go(func() {
			unique := "new-" + strconv.Itoa(i)
			added, err := SaveDiscoveredHosts(path, []Host{
				{Name: unique, Host: unique, Port: 22},
				{Name: "existing-duplicate", Host: "server", Port: 2222},
			})
			if err != nil || len(added) != 1 || added[0].Name != unique {
				t.Errorf("append de %q = %v, %v", unique, added, err)
			}
		})
	}
	wg.Wait()
	cfg, err := LoadConfig(path)
	if err != nil || len(cfg.Hosts) != workers+1 || !cfg.Config.MCP.Enabled {
		t.Fatalf("configuração após gravações concorrentes = %+v, %v", cfg, err)
	}
	data := readFixture(t, path)
	for _, want := range []string{"# inventário", "note: keep", "owner: ops"} {
		if !strings.Contains(data, want) {
			t.Fatalf("conteúdo %q perdido na gravação:\n%s", want, data)
		}
	}
	writeFixture(t, path, strings.Replace(data, "auto_create: true", "auto_create: false", 1))
	added, err := SaveDiscoveredHosts(path, []Host{{Name: "blocked", Host: "blocked"}})
	if err != nil || len(added) != 0 {
		t.Fatalf("append com auto_create desativado = %v, %v", added, err)
	}
}

func writeFixture(t *testing.T, path, data string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func readFixture(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}
