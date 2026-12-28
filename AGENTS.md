# AGENTS.md

## Visao geral

Este repositorio contem o `sshControl` (`sc`), uma CLI em Go para conexoes SSH com:

- modo interativo em TUI
- conexao direta por linha de comando
- execucao de comandos em lote
- suporte a jump host
- transferencia de arquivos via SFTP
- port forwarding
- auto-atualizacao via GitHub Releases

O ponto de entrada e [`main.go`](main.go). A aplicacao usa `cobra` para a CLI, `bubbletea/bubbles/lipgloss` para a TUI, `x/crypto/ssh` para SSH e `pkg/sftp` para transferencia de arquivos.

## Equipe de agentes do projeto

O agente principal coordena a tarefa, mantém as decisões de arquitetura e integra as mudanças. Para decisões que atravessam várias áreas, o perfil recomendado para a sessão principal é `gpt-6.3-astra` com esforço `high`.

| Perfil | Quando usar | Modelo e esforço |
| --- | --- | --- |
| [`sc_go_ssh`](.codex/agents/sc_go_ssh.toml) | Go, CLI, TUI, configuração, atualização, SSH e execução de actions | `gpt-6.2-sol` · `high` |
| [`sc_mcp`](.codex/agents/sc_mcp.toml) | Protocolo MCP, ferramentas, esquemas e integração com a execução do `sc` | `gpt-6.2-sol` · `medium` |
| [`sc_skill_catalog`](.codex/agents/sc_skill_catalog.toml) | Skill, documentação de uso, exemplos de actions e catálogo | `gpt-6.2-sol` · `medium` |
| [`sc_reviewer`](.codex/agents/sc_reviewer.toml) | Revisão independente de contratos, diffs e riscos de regressão | `gpt-6.3-astra` · `high` |

- Use a sessão principal para tarefas pontuais. Delegue frentes independentes aos perfis correspondentes, com até três subagentes em paralelo. Para localizar código ou triar uma falha simples, use o `explorer` com `gpt-6-luna` e esforço `low` quando o modelo estiver disponível.
- Em mudanças que atravessam várias áreas, registre os contratos compartilhados, as dependências e o critério de aceite no diretório local `tasks/`. Defina a interface comum antes de distribuir alterações de implementação.
- Atribua a cada agente o objetivo, os arquivos sob sua responsabilidade e as verificações esperadas. Isole edições paralelas em worktrees temporárias e deixe a integração de arquivos compartilhados, como `main.go`, com o agente principal.
- Antes de integrar mudanças que afetem conexões, credenciais, execução remota ou interfaces públicas, solicite revisão independente. Cada agente devolve os arquivos alterados ou revisados, as verificações realizadas e os pontos pendentes.

## Mapa do codigo

### Entrada e roteamento

- [`main.go`](main.go): define comandos Cobra, flags globais, manual embutido, fluxo principal e verificacao assincrona de atualizacao.
- Fluxos principais:
  - sem argumentos: abre a TUI
  - `sc <host>`: conexao direta
  - `sc -c "...":` execucao remota
  - `sc -c "..." -l ...`: execucao paralela em varios hosts
  - `sc cp ...`: SFTP
  - `sc port-forward ...`: tunel local -> remoto
  - `sc update`: consulta GitHub Releases e substitui o binario atual

### Configuracao

- [`config/init.go`](config/init.go): prepara `config.yaml`, `mcp/` e `mcp_roles/` na primeira execucao. `SCCONFIG` seleciona um diretorio de perfil alternativo a `~/.sshControl/`.
- [`config/config.go`](config/config.go): structs YAML, resolucao de usuario efetivo, hosts, tags, jump hosts, expansao de `~/` e persistencia do arquivo.
- [`config/migrate.go`](config/migrate.go): valida `schema_version` e migra perfis legados com backup.

Regras relevantes:

- `default_user` e usado quando `-u` nao e informado.
- `auto_create: true` salva hosts acessados com sucesso que ainda nao existiam no config.
- hosts com tag `autocreated` ficam fora da TUI, mas continuam validos para CLI e tags.
- `proxy` e `proxy_port` habilitam o tunel reverso quando `-p` e usado.

### Conexao SSH

- [`cmd/ssh.go`](cmd/ssh.go): nucleo da conexao SSH.
- `SSHConnection` concentra autenticacao, jump host, shell interativo, execucao de comando, instalacao automatica de chave publica, proxy reverso e logs verbose.
- Autenticacao tentada nesta ordem:
  - chaves privadas do usuario efetivo
  - SSH agent
  - senha prefornecida ou prompt interativo

Observacoes importantes:

- [`cmd/host_keys.go`](cmd/host_keys.go) valida chaves dos destinos e jump hosts em `~/.ssh/known_hosts` e registra chaves novas.
- existe um wrapper para SSH agent, mas `SSHAgentClient.Signers()` retorna `nil, nil`; na pratica, o suporte ao agent nao esta implementado de forma funcional.
- a auto-instalacao de chave publica depende do arquivo `<private_key>.pub`.

### Fluxos de comando

- [`cmd/direct.go`](cmd/direct.go): resolve host do config ou string direta `user@host:port`, aplica usuario efetivo e executa conexao unica.
- [`cmd/multiple.go`](cmd/multiple.go): expande `@tag`, executa em paralelo com goroutines, agrega resultados e pode auto-criar hosts.
- [`cmd/menu.go`](cmd/menu.go): TUI com filtro por texto e tags, com hosts `autocreated` ocultos.
- [`cmd/cp.go`](cmd/cp.go): download/upload via SFTP, inclusive upload paralelo para varios hosts.
- [`cmd/port_forward.go`](cmd/port_forward.go): listener local em `127.0.0.1` por padrao, configuravel via `--bind`, e tunel TCP via SSH.
- [`cmd/tunnel.go`](cmd/tunnel.go): tunel SOCKS5 local via jump host, com gerenciamento de sessoes em background.

## Como pensar ao alterar este projeto

- Preserve o comportamento dual: config + host direto. Quase todos os fluxos aceitam tanto alias do YAML quanto `user@host:port`.
- Mudancas em autenticacao afetam `direct`, `multiple`, `cp` e `port-forward`; valide todos esses caminhos.
- A precedencia de usuario importa: `-u` > `default_user` > primeiro usuario configurado.
- Se adicionar novos campos em `config.yaml`, atualize o template em [`config/init.go`](config/init.go) e mantenha compatibilidade em [`config/migrate.go`](config/migrate.go).
- Se alterar o formato dos resultados de execucao/transferencia, revise a experiencia de terminal; muita coisa depende de saida humana legivel.
- Em `cp up -l`, o parser identifica o arquivo local pelo primeiro argumento que existe no filesystem. Mudancas nessa area exigem cuidado para nao quebrar parsing ambiguo.

## Build e verificacao

Comandos uteis:

- `go build ./...`
- `go test ./...`
- `make build`

O repositorio tem testes automatizados. Em mudancas de comportamento, cubra os casos afetados, como parsing, resolucao de config, migracao YAML e expansao de tags.

## Expectativas para futuros agentes

- Antes de editar, leia `main.go` e o arquivo do fluxo afetado em `cmd/`.
- Se a mudanca tocar configuracao, leia tambem `config/init.go`, `config/config.go` e `config/migrate.go`.
- Nao assuma suporte real a SSH agent sem implementar `SSHAgentClient.Signers()`.
- Nao introduza regressao no modo interativo quando mexer na listagem de hosts; `autocreated` deve continuar oculto na TUI.
- Mantenha comentarios e mensagens voltados ao usuario em portugues, que e o idioma predominante do projeto.
- Use ingles nos nomes dos subcomandos e das flags da CLI. Mantenha em portugues as descricoes, os comentarios dos exemplos e os textos de ajuda, inclusive os gerados pelo Cobra.
