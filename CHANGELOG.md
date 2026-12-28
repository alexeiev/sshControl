# Changelog

Todas as mudanças notáveis neste projeto serão documentadas neste arquivo.

O formato é baseado em [Keep a Changelog](https://keepachangelog.com/pt-BR/1.0.0/),
e este projeto adere ao [Semantic Versioning](https://semver.org/lang/pt-BR/).

## [Unreleased]

- Adiciona `sc ai catalog list`, `show` e `install` para consultar o catálogo público e instalar actions no perfil local.
- A listagem do catálogo usa cache e aceita `--refresh`. O menu interativo verifica novidades em segundo plano.
- O menu principal revalida a versão do catálogo ao abrir. `sc ai catalog` abre uma TUI com busca, inspeção e instalação confirmada.
- Adiciona histórico por action e atualização confirmada no catálogo, com backup da definição local e nova aprovação.

### Added

- Adiciona o menu `sc ai` com os subcomandos `action`, `mcp` e `skill`. Os comandos `sc action` e `sc mcp` continuam disponíveis para automações existentes.
- `sc ai skill` exporta um único `SKILL.md` com referências e exemplos para instalação no Codex ou no Claude Code.

### Changed

- **Mudança incompatível em `SCCONFIG`**. A variável agora aponta para um diretório de perfil que contém `config.yaml`. Se o valor anterior terminava em `config.yaml`, selecione o diretório pai. Para um YAML com outro nome, copie-o como `config.yaml` em um diretório dedicado e indique esse diretório.
- O primeiro comando que usa o inventário migra um `config.yaml` sem versão para `schema_version: 1`, adiciona `config.mcp.enabled: false` quando ausente e anuncia o caminho da cópia de segurança do original.
- O MCP adota na próxima chamada o vínculo reaprovado com `sc ai action enable <id> --mcp` para uma ferramenta já publicada com o mesmo YAML.
- Adiciona `sc ai mcp --instance <nome>` para identificar processos de clientes diferentes. Ao bloquear um YAML reaprovado em uma conexão antiga, o erro indica a instância e o PID a reconectar.
- Os vínculos das actions aceitam `exclude.tags` e `exclude.hosts` para filtrar os alvos. A prévia mostra os aliases excluídos e os motivos.
- Os vínculos aceitam `hosts` para selecionar uma lista de aliases. O SC aplica `access: read_only` ou `access: read_write` ao efeito declarado da action antes de conectar.
- Adiciona `sc ai mcp start`, `status`, `logs` e `stop` para diagnosticar e encerrar sessões MCP por perfil. Seus logs ficam em `logs/mcp/` dentro do perfil.
- Novos logs dos túneis são gravados em `~/.sshControl/logs/tunnels/`.
- Actions com `effect: read` aceitam um subconjunto dos alvos aprovados por chamada, via `--host` na CLI ou pelo filtro de aliases no MCP.

## [1.2.2] - 2026-12-27

### Fixed

- Restringe os downloads recursivos com `sc cp down -r` ao diretório escolhido, validando os nomes recebidos do servidor SFTP e bloqueando gravações fora do destino por links simbólicos.
- Mantém a senha fornecida com `-a` ou `-P` restrita ao servidor de destino. O jump host autentica com suas próprias chaves ou solicita uma senha separada quando o modo permite.
- Restringe as leituras de `sc cp up -r` à árvore local selecionada e recusa links simbólicos encontrados durante a travessia.
- Exige autenticação no proxy SOCKS5 de `sc tunnel`. As credenciais de cada sessão ficam no arquivo privado indicado ao iniciar o túnel, compatível com `curl --config`.
- Faz `sc port-forward` escutar em loopback por padrão. Use `--bind` para publicar o encaminhamento em outro endereço local.
- Preserva as opções e os comentários das entradas em `authorized_keys` ao instalar automaticamente chaves ausentes.
- Define o proprietário como `root` e o modo como `0755` ao instalar o binário com privilégios administrativos, inclusive pelo instalador do site.

## [1.2.1] - 2026-11-04

### Fixed

- Corrige falsos alertas de chave SSH divergente ao compartilhar `known_hosts` com o OpenSSH: prioriza algoritmos já cadastrados para cada host e prefere Ed25519 em servidores novos, com alternativas ECDSA e RSA/SHA-2
- Aplica a seleção de algoritmos separadamente ao destino e ao jump host, preservando entradas existentes e o bloqueio de chaves realmente alteradas
- Corrige `-u, --user` e `default_user` em `cp up`, `cp down` e `port-forward`: destinos sem `usuario@` não substituem mais o usuário efetivo pelo usuário local da máquina

### Added

- Testes de flags curtas e longas, posições e combinações em subcomandos, rejeição de opções incompatíveis e autenticação SSH da CLI com usuário, senha de `SCPW` e jump host
- Testes SFTP de upload e download, arquivos vazios, diretórios recursivos, envio para múltiplos hosts e transferência via jump host
- Relatório de cobertura como artefato `go-coverage` na CI, com execução dos testes usando `-race`

### Changed

- Unifica os resultados de comandos remotos e transferências SFTP em um template único, com o usuário efetivo de cada host, indicadores de sucesso/falha e resumo com duração
- Padroniza cabeçalhos com detalhes do jump host e separadores de conexões, port forwarding e tunnels; cópias na CLI apresentam o relatório final sem linhas de progresso intercaladas

## [1.2.0] - 2026-11-03

### Added

- **Validação de host keys SSH** usando `~/.ssh/known_hosts`, compartilhado com o SSH convencional e independente de `SCCONFIG`
  - Chaves de servidores desconhecidos são aceitas e salvas automaticamente, inclusive em lotes e tunnels em background
  - Chaves conhecidas e iguais permitem a conexão; chaves diferentes bloqueiam a conexão com um alerta
  - Nova flag global **`-i, --ignore-host-key`** permite uma chave divergente somente naquela execução, com aviso e sem sobrescrever a entrada existente
  - Após verificar a identidade do servidor, o usuário também pode remover a entrada antiga do `known_hosts` para cadastrar a nova chave na próxima conexão
  - Disponível em conexões diretas, TUI, comandos em lote, SFTP, port forwarding e tunnels, validando tanto o destino quanto o jump host
  - Compatível com entradas OpenSSH com hash, portas alternativas e endereços IPv6 na verificação de chaves
- Testes de regressão para validação e cadastro de chaves, divergências, revogação, concorrência, handshakes diretos e via jump host e herança das flags curta e longa
- Checks de qualidade na CI com `golangci-lint`: relatório completo como artefato e bloqueio de novas ocorrências em pushes e Pull Requests
- Auditoria de vulnerabilidades alcançáveis com `govulncheck` na CI
- Análise CodeQL de Go e GitHub Actions em pushes, Pull Requests e execuções semanais, com resultados no Code scanning do GitHub
- Badge do workflow CodeQL no README

### Changed

- Versão mínima do Go atualizada para 1.26; CI e release usam o patch mais recente da série 1.26
- Actions atualizadas para Node.js 24 e runners Linux fixados em `ubuntu-24.04`
- Publicação do site migrada para um workflow próprio do GitHub Pages, com preparação do artefato nos PRs e deploy dos arquivos de `docs` após o merge na `main`
- README, manual e site atualizados com a política de host keys e o uso de `-i, --ignore-host-key`

### Security

- Remove a aceitação incondicional de host keys em conexões diretas e via jump host; chaves revogadas e arquivos inválidos permanecem bloqueados mesmo com a flag de exceção
- Define `contents: read` no workflow de teste do instalador para limitar as permissões do `GITHUB_TOKEN`
- Atualiza `golang.org/x/crypto` de v0.46.0 para v0.56.0 e suas dependências para corrigir sete vulnerabilidades alcançáveis em SSH identificadas pelo `govulncheck`

## [1.1.0] - 2026-11-03

### Added

- **Configuração por variável de ambiente (`SCCONFIG`)**: permite manter arquivos YAML separados e selecionar qual usar em todos os comandos
  - Ex.: `export SCCONFIG=/diretorio-local/config.yaml` ou `SCCONFIG=/diretorio-local/producao.yaml sc -s`
  - Quando a variável está ausente ou vazia, usa `~/.sshControl/config.yaml`
  - Aceita caminhos absolutos, relativos e iniciados por `~/`
  - Se o arquivo escolhido não existir, cria os diretórios e o template automaticamente
  - A migração de configuração e o salvamento de hosts com `auto_create` usam o arquivo escolhido
  - Erros no caminho informado são exibidos sem recorrer ao arquivo padrão
- Testes de regressão para seleção, criação, migração e persistência da configuração, além da localização do estado dos tunnels
- Documentação de `SCCONFIG` no README, no manual (`sc man`) e no site

### Changed

- O diretório de logs e estado dos tunnels permanece fixo em `~/.sshControl/tunnels`, independentemente do arquivo selecionado por `SCCONFIG`

## [1.0.0] - 2026-09-22

### Added

- **Tunnel SOCKS5 via jump host (`sc tunnel`)**: Abre um tunnel SSH com o jump host e disponibiliza um proxy SOCKS5 local para o navegador (similar ao `ssh -D`)
  - `sc tunnel -j <nome|índice>` roda em background e informa o endereço a configurar no navegador (padrão: `localhost:4000`)
  - `-v` roda em foreground exibindo o tráfego (origem → destino, bytes e duração) e estatísticas ao encerrar
  - Porta local: `--port` > novo campo `local_port_socks` do jump host > `4000`
  - Suporta `-u`, `-a` e `-P`
  - `sc tunnel status` lista os tunnels ativos e `sc tunnel stop [-j <jump>]` encerra um ou todos
  - O proxy escuta apenas em `127.0.0.1` e o DNS é resolvido no jump host
  - Keepalive SSH; se a conexão cair, o tunnel em background é encerrado
- Novo campo `local_port_socks` em `jump_hosts` no `config.yaml`
- **Rotas para alcançar o jump host no `sc tunnel`**: novo objeto `routes` (`gateway` + `networks`) em `jump_hosts`, para quando o jump host só é alcançável por outro equipamento (ex.: VPN em outra máquina)
  - As rotas são criadas via `sudo` antes do tunnel (`route` no macOS, `ip route` no Linux) e removidas pelo `sc tunnel stop` ou Ctrl+C em foreground
  - Rotas pré-existentes são mantidas; falhas desfazem as rotas criadas e impedem a abertura do tunnel
  - `sc tunnel status` exibe as rotas de cada tunnel e rotas pendentes de tunnels que caíram
  - A migração do `config.yaml` adiciona `routes` com `gateway: ""` e `networks: []` aos jump hosts existentes (rotas desativadas até serem preenchidas)

### Changed

- **Múltiplas tags passam a filtrar por interseção (AND)**: ao informar mais de uma tag, apenas os hosts que possuem **todas** as tags são selecionados (antes era feita a união)
  - `sc -s @web @production` lista somente os servidores com as duas tags
  - Vale também para execução remota (`sc -c "..." -l @web @production`), upload (`sc cp up -l`) e tags dentro de arquivos de lista
  - Hosts informados diretamente (nome, IP ou `user@host:porta`) continuam sendo sempre incluídos
  - Filtro da TUI combina múltiplos termos separados por espaço; termos `@tag` exigem a tag exata
- Novas funções `FindHostsByTags` e `HasAllTags` no pacote `config`

### Fixed

- **Migração do `config.yaml` com campos numéricos em listas**: ao adicionar um campo novo em itens de lista (ex.: `jump_hosts`), a migração gravava `""` também em campos numéricos/booleanos, quebrando o carregamento (`cannot unmarshal !!str into int`). Agora esses campos recebem o valor padrão do template (ex.: `local_port_socks: 4000`), e valores `""` já gravados são corrigidos automaticamente
- **Migração de objetos aninhados em itens de lista**: campos do tipo objeto (ex.: `routes` em `jump_hosts`) passam a ser adicionados com seus subcampos vazios, e objetos parciais já existentes são completados

## [0.9.0] - 2026-07-24

### Added

- **Senha via variável de ambiente (`-P, --env-password`)**: Nova flag para fornecer a senha SSH através da variável de ambiente `SCPW`, sem prompt interativo
  - Ideal para automações não interativas (CI/CD, scripts): `export SCPW='senha'` seguido de `sc -P -c "uptime" webserver`
  - Tem precedência sobre `-a, --ask-password`
  - Interrompe a execução com erro claro quando `SCPW` não está definida ou está vazia
  - Disponível em todos os modos: conexão direta, comando único, múltiplos hosts (`-l`), SFTP (`sc cp up`/`sc cp down`) e port forward
- Novo arquivo `cmd/password.go` com a função compartilhada `ResolvePassword` que centraliza a resolução de senha (variável `SCPW` → prompt `-a` → vazia)
- **Seleção de usuário por índice na opção `-u`**: Além do nome, a flag `-u` agora aceita o índice (1-based) do usuário cadastrado no `config.yaml`, seguindo o mesmo padrão já existente para jump hosts (`-j`)
  - Ex.: `sc -u1 webserver` usa o primeiro usuário da lista; `sc -u 2 webserver` usa o segundo
  - Mensagem de erro para usuário inválido agora lista os usuários disponíveis com seus índices
  - Novas funções `GetUserByIndex` e `ResolveUser` no pacote `config` (nome ou índice)
- **Listagem de usuários no `sc -s`**:
  - `sc -s` (sem filtro) agora lista também os usuários cadastrados com seus índices, além de jump hosts e servidores
  - Novo filtro especial `sc -s @users` (ou `@user`) exibe apenas os usuários com seus índices

### Changed

- **Resolução de índice mais estrita para `-u` e `-j`**: um identificador só é tratado como índice quando é inteiramente numérico (`strconv.Atoi`); qualquer valor com letras (ex.: `2fa`) passa a ser resolvido por nome. Antes, o parsing por `fmt.Sscanf` aceitava o prefixo numérico e podia interpretar `2fa` como índice `2`

## [0.8.0] - 2026-03-20

### Added

- **Suporte a arquivo texto na opção `-l`**: Agora o sshControl aceita listas de hosts informadas por arquivo, além da sintaxe tradicional com hosts separados por espaço
  - Aceita arquivos texto com hosts separados por vírgula, ponto e vírgula ou um host por linha
  - Suporta o uso de IPs, aliases do `config.yaml` e tags (`@tag`) dentro da mesma lista
  - Funciona tanto na execução remota em múltiplos hosts (`sc -c "comando" -l lista.txt`) quanto no upload via SFTP (`sc cp up -l lista.txt arquivo destino`)
  - Permite combinar arquivo de lista com hosts e tags passados diretamente na linha de comando
- Novo arquivo `cmd/host_inputs.go` com o parser compartilhado para resolução de hosts, tags e arquivos de lista

## [0.7.1] - 2026-03-11

### Added

- Suíte inicial de testes automatizados para parsing de conexões, expansão de tags, resolução de configuração e comparação de versões
- Workflow de CI para executar `go test ./...` em pushes para `main` e em Pull Requests contra `main`

### Changed

- Workflow de release agora executa os testes antes do build e só publica os binários se a suíte passar
- Comparação de versões do updater agora considera partes numéricas corretamente, evitando erros em versões como `1.10.0` vs `1.9.0`

### Fixed

- Instalação automática de chaves públicas no host remoto agora trata todas as chaves configuradas do usuário, não apenas a primeira
- Verificação e atualização de `authorized_keys` agora é feita via SFTP, removendo a interpolação insegura de chave pública em shell remoto
  
## [0.7.0] - 2026-02-11

### Added

- **Migração automática do config.yaml**: Ao iniciar, o sshControl verifica se o `config.yaml` do usuário possui todas as chaves disponíveis no template atual e adiciona automaticamente as faltantes
  - Chaves de configuração ausentes (ex: `auto_create`, `proxy`, `proxy_port`, `dir_cp_default`, `jump_hosts`) são adicionadas com valores padrão do template
  - Campos faltantes em itens de listas existentes também são adicionados (ex: `tags: []` em hosts que não possuíam o campo)
  - Comentários explicativos do template são preservados nas chaves adicionadas
  - Dados existentes do usuário nunca são removidos ou sobrescritos
  - Processo é idempotente: execuções subsequentes não geram alterações desnecessárias
  - Mensagem informativa exibida apenas quando há atualizações no config
- Novo arquivo `config/migrate.go` com lógica de migração baseada em deep merge via `yaml.Node`

## [0.6.0] - 2026-02-10

### Added

- **Modo Debug/Verbose (`-v, --verbose`)**: Nova flag para exibir informações detalhadas durante a conexão SSH, facilitando diagnósticos de problemas
  - Exibe métodos de autenticação disponíveis (chaves SSH, SSH Agent, senha)
  - Mostra status de cada chave SSH (sucesso/falha ao carregar)
  - Detalha o fluxo de conexão (direta ou via jump host com tunnel)
  - Informa configuração de PTY, proxy reverso e instalação de chaves públicas
  - Disponível em todos os modos: interativo, direto, múltiplos hosts, SFTP e port forward
  - Mensagens com prefixo `[DEBUG]` enviadas para stderr (não interfere no output normal)

### Changed

- **Flag de versão alterada de `-v` para `-V`**: A flag curta para exibir a versão foi movida para `-V` (`--version` permanece inalterado), liberando `-v` para o modo verbose/debug

## [0.5.2] - 2026-02-03

### Fixed

- **Suporte a múltiplas chaves SSH**: Corrigido bug onde apenas a primeira chave SSH da lista `ssh_keys` era utilizada para autenticação. Agora todas as chaves configuradas para o usuário são tentadas em sequência até encontrar uma válida
- **Validação de chaves SSH otimizada**: A validação de existência de chaves públicas (`.pub`) agora é executada apenas para o usuário efetivo da conexão, não para todos os usuários do config.yaml


## [0.5.1] - 2026-02-02

### Changed

- Port Forward agora faz bind em `0.0.0.0` em vez de `127.0.0.1`, permitindo conexões de outras máquinas na rede

### Fixed

- Correção no campo `dir_cp_default`: agora aplica valor default `~/sshControl` automaticamente quando o campo está vazio no config.yaml existente

## [0.5.0] - 2026-02-01

### Added

- **Port Forward (Túnel SSH)**: Novo comando `sc port-forward` para encaminhar portas locais para remotas
  - Sintaxe: `sc port-forward <host> <local_port:remote_port>`
  - Similar ao `kubectl port-forward` ou `ssh -L`
  - Logs em tempo real de cada conexão (origem, bytes transferidos, duração)
  - Estatísticas da sessão ao encerrar (total de conexões, bytes enviados/recebidos)
  - Suporte a jump hosts (`-j`), usuário específico (`-u`) e senha (`-a`)
  - Encerramento gracioso com Ctrl+C
- Novo arquivo `cmd/port_forward.go` com implementação completa do port forwarding

## [0.4.2] - 2026-01-27

### Fixed

- Correção do CheckUpdater sendo executado antes da conexão SSH (causava delay na conexão)

## [0.4.1] - 2026-01-26

### Fixed

- Filtro por tag na listagem de servidores: `sc -s @tag` para filtrar hosts por tag (consistente com `-l @tag`)


## [0.4.0] - 2026-01-26

### Added

- **Cópia de Arquivos via SFTP**: Novo comando `sc cp` para transferência de arquivos
  - `sc cp down` para download de arquivos/diretórios do servidor remoto
  - `sc cp up` para upload de arquivos/diretórios para servidor(es) remoto(s)
  - Suporte a cópia recursiva de diretórios com flag `-r`
  - Upload para múltiplos hosts em paralelo com flag `-l`
  - Barra de progresso durante transferências
  - Suporte a jump hosts com flag `-j`
- Campo `dir_cp_default` no `config.yaml` para definir diretório padrão de downloads
- Detecção automática de expansão de `~` pelo shell local, convertendo para home do usuário remoto

### Changed

- Formato de uso dos comandos `cp up` e `cp down` agora segue `sc cp <subcomando> [flags] <args>`
- Template de configuração padrão inclui campo `dir_cp_default: ~/sshControl`

## [0.3.1] - 2026-01-26

### Added

- Adicionando o Release Notes da versão na função `sc update`

### Fixed

- Correção no template do config.yaml

## [0.3.0] - 2026-01-23

### Added

- Sistema de **Tags para Hosts**: Agrupe hosts por tags para organização e execução em lote
- Campo `tags: []` no cadastro de hosts no `config.yaml`
- Sintaxe `@tagname` para executar comandos em todos os hosts de uma tag
- Suporte a múltiplas tags na mesma execução (`sc -c "cmd" -l @web @database`)
- Combinação de tags com hosts específicos (`sc -c "cmd" -l @web server1`)
- Filtro por tags na TUI (digite `/` e busque pelo nome da tag)
- Exibição de tags na listagem de servidores (`sc -s`)
- Funções `FindHostsByTag()` e `GetAllTags()` no pacote config
- **Auto-criação de Hosts**: Opção `config.auto_create` para salvar automaticamente hosts não cadastrados
- Comando `sc man` com manual completo e exemplos de uso detalhados
- Hosts criados automaticamente recebem a tag `autocreated`
- Hosts com tag `autocreated` não aparecem na TUI mas podem ser usados via CLI e `@autocreated`
- Mensagem informativa após conexão/execução bem-sucedida solicitando finalização da configuração

### Changed

- Formato de saída do comando `sc -s` agora inclui coluna de Tags
- TUI exibe tags dos hosts na descrição (entre colchetes)
- TUI filtra automaticamente hosts com tag `autocreated`
- Template de configuração padrão inclui exemplos de tags e opção `auto_create`
- Help (`sc --help`) simplificado com exemplos básicos e referência ao `sc man`

## [0.2.1.1] - 2026-01-22

### Added

- Auto-instalação de chaves SSH públicas nos servidores remotos após primeira conexão bem-sucedida
- Validação de existência de arquivos `.pub` para chaves privadas configuradas com avisos informativos
- Flag `-a, --ask-password` para solicitar senha antecipadamente (útil para automações e scripts)
- Mensagens de erro melhoradas sugerindo uso de `-a` quando autenticação falha

### Changed

- Modo múltiplos hosts agora NÃO solicita senha automaticamente (evita interrupção em loops/automações)
- Senha em múltiplos hosts só é solicitada se flag `-a` for especificada
- Campo `InteractivePasswordAllowed` adicionado à struct `SSHConnection` para controle de prompt interativo

### Fixed

- Corrigido problema de múltiplas solicitações de senha simultâneas em modo múltiplos hosts
- Corrigido prompts de senha sobrepostos quando executando comandos em paralelo sem chave SSH instalada
- Mensagens de erro agora são mais claras, indicando quando usar `-a` para fornecer senha

## [0.2.1] - 2026-01-22

### Added

- Suporte a tunnel SSH reverso para compartilhar proxy HTTP/HTTPS/FTP (`-p, --proxy`)
- Configuração de proxy no `config.yaml` (campos `proxy` e `proxy_port`)
- Status do proxy exibido no banner da TUI
- Documentação completa sobre uso de proxy no README.md

## [0.2.0] - 2026-01-21

### Added
- Funcionalidade de proxy reverso via SSH para compartilhar proxy da máquina local com hosts remotos

### Changed
- Melhorias na documentação

## [0.1.4] - 2026-01-21

### Fixed
- Correção na execução direta de conexão SSH
- Modo silencioso adicionado no curl do script de instalação

## [0.1.3] - 2026-01-20

### Fixed
- Correção na apresentação da versão na TUI

## [0.1.2] - 2026-01-20

### Added
- Verificação automática de atualizações ao executar o comando

### Fixed
- Melhorias no texto de ajuda do comando update

## [0.1.1] - 2026-01-20

### Fixed
- Correção no script de instalação
- Correção no bug de captura de output no script de instalação
- Atualização das versões de imagem do macOS no GitHub Actions

## [0.1.0] - 2026-01-20

### Added
- GitHub Pages para documentação
- Licença GPL-3.0 ao projeto

### Changed
- Modificada a forma de download dos binários

## [0.0.9] - 2026-01-20

### Added
- Primeira versão pública estável
- Modo interativo (TUI) com menu visual
- Modo direto de conexão via CLI
- Suporte completo a Jump Hosts
- Execução de comandos em múltiplos hosts simultaneamente
- Autenticação flexível (chaves SSH, SSH Agent, senha)
- Sistema de auto-atualização

### Fixed
- Correção de módulos e adição de informação de versão
- Correção do bug que pedia senha múltiplas vezes para usuários sem chave SSH
- Correção no tratamento de Jump Hosts com múltiplas máquinas e usuários diferentes

[Unreleased]: https://github.com/alexeiev/sshControl/compare/v1.2.2...HEAD
[1.2.2]: https://github.com/alexeiev/sshControl/compare/v1.2.1...v1.2.2
[1.2.1]: https://github.com/alexeiev/sshControl/compare/v1.2.0...v1.2.1
[1.2.0]: https://github.com/alexeiev/sshControl/compare/v1.1.0...v1.2.0
[1.1.0]: https://github.com/alexeiev/sshControl/compare/v1.0.0...v1.1.0
[1.0.0]: https://github.com/alexeiev/sshControl/compare/v0.9.0...v1.0.0
[0.9.0]: https://github.com/alexeiev/sshControl/compare/v0.8.0...v0.9.0
[0.8.0]: https://github.com/alexeiev/sshControl/compare/v0.7.0...v0.8.0
[0.7.0]: https://github.com/alexeiev/sshControl/compare/v0.6.0...v0.7.0
[0.6.0]: https://github.com/alexeiev/sshControl/compare/v0.5.2...v0.6.0
[0.5.2]: https://github.com/alexeiev/sshControl/compare/v0.5.1...v0.5.2
[0.5.1]: https://github.com/alexeiev/sshControl/compare/v0.5.0...v0.5.1
[0.5.0]: https://github.com/alexeiev/sshControl/compare/v0.4.2...v0.5.0
[0.4.2]: https://github.com/alexeiev/sshControl/compare/v0.4.1...v0.4.2
[0.4.1]: https://github.com/alexeiev/sshControl/compare/v0.4.0...v0.4.1
[0.4.0]: https://github.com/alexeiev/sshControl/compare/v0.3.1...v0.4.0
[0.3.1]: https://github.com/alexeiev/sshControl/compare/v0.3.0...v0.3.1
[0.3.0]: https://github.com/alexeiev/sshControl/compare/v0.2.1.1...v0.3.0
[0.2.1.1]: https://github.com/alexeiev/sshControl/compare/v0.2.1...v0.2.1.1
[0.2.1]: https://github.com/alexeiev/sshControl/compare/v0.2.0...v0.2.1
[0.2.0]: https://github.com/alexeiev/sshControl/compare/v0.1.4...v0.2.0
[0.1.4]: https://github.com/alexeiev/sshControl/compare/v0.1.3...v0.1.4
[0.1.3]: https://github.com/alexeiev/sshControl/compare/v0.1.2...v0.1.3
[0.1.2]: https://github.com/alexeiev/sshControl/compare/v0.1.1...v0.1.2
[0.1.1]: https://github.com/alexeiev/sshControl/compare/v0.1.0...v0.1.1
[0.1.0]: https://github.com/alexeiev/sshControl/compare/v0.0.9...v0.1.0
[0.0.9]: https://github.com/alexeiev/sshControl/releases/tag/v0.0.9
