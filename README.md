# sshControl (sc)

[![Latest Release](https://img.shields.io/github/v/release/alexeiev/sshControl?label=version&color=blue)](https://github.com/alexeiev/sshControl/releases/latest)
[![License](https://img.shields.io/github/license/alexeiev/sshControl?color=green)](https://github.com/alexeiev/sshControl/blob/main/LICENSE)
[![Go Version](https://img.shields.io/github/go-mod/go-version/alexeiev/sshControl)](https://go.dev/)
[![Build Status](https://img.shields.io/github/actions/workflow/status/alexeiev/sshControl/release.yml?branch%3Amain)](https://github.com/alexeiev/sshControl/actions)
[![CodeQL](https://github.com/alexeiev/sshControl/actions/workflows/codeql.yml/badge.svg?branch=main)](https://github.com/alexeiev/sshControl/actions/workflows/codeql.yml)
[![Downloads](https://img.shields.io/github/downloads/alexeiev/sshControl/total?color=orange)](https://github.com/alexeiev/sshControl/releases)

Gerenciador de conexões SSH escrito em Go com interface interativa (TUI) e modo CLI direto.

## Características

- 🚀 **Modo Interativo (TUI)**: Menu visual para seleção de hosts
- ⚡ **Modo Direto**: Conecte rapidamente via linha de comando
- 🔗 **Jump Hosts**: Suporte completo para conexões via bastion/jump hosts
- 🏷️ **Tags para Hosts**: Agrupe hosts por tags e execute comandos em lote por grupo
- 🌐 **Proxy Reverso**: Compartilhe proxy HTTP/HTTPS/FTP da máquina local com hosts remotos
- 📦 **Execução em Lote**: Execute comandos em múltiplos hosts simultaneamente, usando hosts diretos, tags ou arquivos texto
- 🔐 **Autenticação Flexível**: Suporte para chaves SSH, SSH Agent e senha
- 🔑 **Auto-Instalação de Chaves**: Instala automaticamente sua chave pública no servidor após primeira conexão
- 🔒 **Controle de Senha**: Flag `-a` para solicitar senha antecipadamente e `-P` para ler a senha da variável `SCPW` (ideal para automações e CI/CD)
- 🔢 **Seleção por Índice**: Usuários (`-u`) e jump hosts (`-j`) podem ser escolhidos pelo nome ou pelo índice exibido em `sc -s`
- 📝 **Auto-Criação de Hosts**: Salva automaticamente hosts não cadastrados no config.yaml
- 🧩 **Migração Automática do Config**: Atualiza o `config.yaml` sem versão para a v1 e guarda uma cópia do original
- 📁 **Cópia de Arquivos**: Transferência de arquivos via SFTP com suporte a múltiplos hosts
- 🚇 **Port Forward**: Encaminhe portas locais para remotas via túnel SSH (similar ao kubectl port-forward)
- 🧦 **Tunnel SOCKS5**: Proxy SOCKS5 local via jump host para navegar pela rede remota (similar ao `ssh -D`)
- 🔍 **Modo Debug**: Flag `-v` para exibir informações detalhadas da conexão e facilitar diagnósticos
- 🔄 **Auto-Atualização**: Atualize para a versão mais recente com um comando

## Instalação

### Instalação Automática (Recomendado)

O script de instalação detecta automaticamente seu sistema operacional e arquitetura, baixa a versão correta e instala o binário:

```bash
curl -fsSL https://sshcontrol.alexeiev.me/install | bash
```

Ou usando a URL alternativa:
```bash
curl -fsSL https://raw.githubusercontent.com/alexeiev/sshControl/main/install.sh | bash
```

**Instalação customizada**:
```bash
# Instalar em diretório específico
curl -fsSL https://sshcontrol.alexeiev.me/install | bash -s -- --dir=$HOME/.local/bin

# Ver opções disponíveis
curl -fsSL https://sshcontrol.alexeiev.me/install | bash -s -- --help
```

O script automaticamente:
- Detecta seu OS (Linux/macOS) e arquitetura (amd64/arm64)
- Baixa a versão mais recente do GitHub
- Instala em `/usr/local/bin` (ou diretório especificado)
- Remove o atributo de quarentena no macOS (evita aviso de segurança)
- Verifica se a instalação foi bem-sucedida


### Compilar do Código Fonte

```bash
git clone https://github.com/alexeiev/sshControl.git
cd sshControl
make build
# Binários estarão em bin/amd64/sc e bin/arm64/sc
```

## Configuração

O `SCCONFIG` seleciona o diretório do perfil. Quando a variável está ausente ou vazia, o sshControl usa `~/.sshControl`. Caminhos relativos e caminhos iniciados por `~/` também são aceitos.

```bash
export SCCONFIG=/diretorio-local/teste
sc -s

# Selecione um perfil apenas para esta execução
SCCONFIG=/diretorio-local/producao sc -s

# Volte ao perfil padrão
unset SCCONFIG
```

O perfil contém o inventário em `config.yaml`, as definições YAML de actions em `mcp/` e os vínculos locais e estado em `mcp_roles/`. A opção `config.mcp.enabled` é `false` por padrão.

Passar um arquivo a `SCCONFIG` gera erro. Se o valor antigo apontava para um `config.yaml`, indique o diretório pai. Para um YAML com outro nome, copie-o como `config.yaml` em um diretório dedicado e selecione esse diretório.

O primeiro comando que usa o inventário cria um `config.yaml` quando necessário. Se o arquivo existente não tiver versão, o comando adiciona `schema_version: 1` na raiz e `config.mcp.enabled: false` quando ausente, preservando os dados. O `sc` anuncia o caminho da cópia de segurança, `config.yaml.v0.bak` ou um nome com sufixo numérico se esse já existir.

Para voltar a um binário anterior, guarde uma cópia do arquivo atual e restaure a cópia de segurança no caminho original. Na versão anterior, use `SCCONFIG` com o caminho do arquivo YAML.

O `~/.ssh/known_hosts`, o estado dos túneis em `~/.sshControl/tunnels/` e os logs dos túneis em `~/.sshControl/logs/tunnels/` são compartilhados entre perfis. Os logs MCP ficam em `logs/mcp/` dentro de cada perfil.

Para verificar uma definição YAML de action offline, use `sc ai action validate <arquivo>`. Os campos aceitos estão no [JSON Schema da action v1](internal/actions/action-v1.schema.json).

### Menu de IA

`sc ai` mostra os comandos para gerenciar actions (`action`), consultar o catálogo comunitário (`catalog`), operar o servidor MCP (`mcp`) e exportar a skill (`skill`). As formas `sc ia`, `sc action` e `sc mcp` continuam aceitas em scripts e configurações de clientes existentes. Para se conectar a um host com o alias `ai` ou `ia`, use `sc -- ai` ou `sc -- ia`.

#### Instalar uma action do catálogo público

```bash
sc ai catalog
sc ai catalog list
sc ai catalog list --refresh
sc ai catalog show linux.health
sc ai catalog install linux.health
sc ai catalog update linux.health
```

O catálogo informa a versão, o autor, o efeito e os requisitos da action. A instalação verifica os arquivos da publicação e grava a definição em `mcp/linux.health.yaml` no perfil escolhido por `SCCONFIG`. O SC recusa a instalação se o ID já existir no perfil. Adapte o vínculo de exemplo exibido para `mcp_roles/linux-fleet.yaml`, confira o plano com `sc ai action run linux.health --dry-run` e aprove com `sc ai action enable linux.health --mcp` se quiser disponibilizar a ferramenta ao agente. [Catálogo público e guia de contribuição](https://github.com/alexeiev/sshcontrol-mcp)

Ao abrir o menu interativo com `sc`, o SC consulta a versão do catálogo em segundo plano. Quando a publicação muda, o SC valida o novo índice antes de atualizar o cache e avisa se houver IDs novos. O primeiro aviso informa quantas actions estão disponíveis.

`sc ai catalog` abre o catálogo em um terminal, carrega a lista do cache e confere a publicação em segundo plano. Use `/` para buscar por grupo, action, autor ou estado. Os filtros podem ser combinados, como `grupo:linux estado:disponível` ou `grupo:openshift autor:@alexeiev`. Use `Enter` para ver a versão e os demais detalhes, ou `r` para consultar a publicação e reler o estado local. Nos detalhes, use `i` para iniciar a instalação e `s` para confirmar a definição exibida.

O estado é **disponível** quando a action está ausente no perfil e **desatualizado** quando o YAML local difere da publicação, inclusive por personalização, ou quando há uma versão mais recente que a registrada. O estado **instalado** indica que o YAML coincide com o publicado e que o catálogo não oferece uma versão mais recente. A instalação preserva definições que já existem no perfil.

Para atualizar uma action, abra os detalhes com `Enter` e leia as novidades da publicação. Use `u` e confirme com `s`. Também é possível usar `sc ai catalog update <id>` em um terminal e confirmar digitando `sim`. O YAML anterior fica em `mcp_backups/`, com um nome como `linux.health_v0.0.1.yaml` quando a versão é conhecida ou `linux.health_local.yaml` quando a cópia é personalizada ou anterior ao registro de versões.

A atualização preserva o vínculo local. Confira os destinos com `sc ai action run <id> --dry-run`. Para voltar a usar a action no MCP, aprove a nova definição com `sc ai action enable <id> --mcp` e reconecte o cliente. `sc ai action disable <id>` revoga a aprovação e preserva o YAML.

`sc ai catalog list` reutiliza o último índice válido por 24 horas e, se a origem estiver indisponível, exibe a cópia existente com um aviso. Use `sc ai catalog list --refresh` para consultar a publicação atual imediatamente. O índice fica no cache do usuário, compartilhado pelos perfis.

No macOS, o arquivo fica em `~/Library/Caches/sshControl/catalog.json`. No Linux, fica em `$XDG_CACHE_HOME/sshControl/catalog.json` quando essa variável está definida, ou em `~/.cache/sshControl/catalog.json`.

### Actions no terminal

Salve a definição em `mcp/<id>.yaml` e o vínculo em `mcp_roles/<target>.yaml` dentro do perfil. O `target` é o nome lógico declarado na action. Escolha um seletor por vínculo. Use `host` para um alias, `hosts` para uma lista de aliases distintos e únicos no inventário ou `tags` para selecionar quem tem todas as tags informadas. `jump_host` e `values` são opcionais.

Para retirar hosts dessa seleção, use o mapa opcional `exclude`. O SC exclui um candidato se ele tiver qualquer tag de `exclude.tags` ou se o alias dele estiver em `exclude.hosts`.

```yaml
tags: [prod]
exclude:
  tags: [ansible]
  hosts: [dns, traefik, apache]
```

O dry-run e a revisão de aprovação mostram os hosts excluídos e seus motivos. No JSON da prévia, os alvos ficam em `targets` e as exclusões em `excluded_hosts`. Reaprove a action para aplicar os novos filtros.

```bash
sc ai action list
sc ai action run linux.health --dry-run
sc ai action enable linux.health
sc ai action run linux.health --json
sc ai action disable linux.health
```

A aprovação é interativa e vale para a revisão, os alvos e o vínculo exibidos. O modo SSH de actions usa chaves privadas configuradas e exige a identidade do destino e do bastion em `known_hosts`. Caminhos relativos de chaves nas actions são resolvidos a partir do diretório do perfil. A execução da CLI tem aprovação própria e funciona quando `config.mcp.enabled` está desligado.

Use `sc ai action validate <arquivo> --sample <saida> --param nome=valor` para conferir a interpretação de uma saída offline. O comando `run` aceita os mesmos parâmetros declarados e usa código de saída `1` quando há resultado parcial ou falha. `--json` preserva o estado e o código remoto por host.

#### Acesso da role e efeito da action

Para selecionar hosts pelo nome e permitir apenas actions declaradas de leitura, configure o vínculo:

```yaml
hosts: [dns, traefik]
access: read_only
```

Declare `effect: read` no YAML da action de consulta. Para uma action que altera o ambiente, declare `effect: write` e use um vínculo com `access: read_write`.

| Acesso no vínculo | Actions aceitas |
| --- | --- |
| Omitido | Actions sem `effect` e actions com `effect: read`. |
| `read_only` | Actions com `effect: read`. |
| `read_write` | Actions com `effect: read` ou `effect: write`. |

A CLI e o MCP verificam essa política antes do SSH. O dry-run e a aprovação exibem o efeito declarado e o acesso quando configurados. Editar o efeito muda a definição da action e exige reaprová-la e reconectar o MCP. Editar apenas o acesso ou a lista de hosts muda o vínculo. Depois da aprovação MCP, a próxima chamada usa o novo plano.

O efeito é declarado no YAML e revisado na aprovação. Para impor a restrição também no destino, use uma identidade com as permissões necessárias às operações aprovadas. Em Linux, um perfil de leitura pode usar uma credencial dedicada a um comando forçado que só aceita as consultas autorizadas. Em OpenShift, use no vínculo um contexto cuja identidade tenha as permissões RBAC de leitura necessárias. [OpenSSH](https://man.openbsd.org/sshd.8#command=~2) · [Kubernetes RBAC](https://kubernetes.io/docs/reference/access-authn-authz/rbac/)

#### Selecionar hosts em uma consulta

Uma action com `effect: read` aceita um ou mais aliases exatos do plano aprovado. Se sua cópia de `linux.health` veio do catálogo com o efeito omitido, declare `effect: read` e reaprove a definição. Com o vínculo de leitura do exemplo acima, consulte apenas `dns`. Use `--host` uma vez por alias. A CLI mostra os alvos selecionados no dry-run.

```bash
sc ai action run linux.health --host dns --dry-run
sc ai action run linux.health --host dns --json
```

O filtro vale para a chamada atual. Sem filtro, a action executa em todos os alvos do plano. Se algum alias solicitado estiver fora do plano, inclusive por uma exclusão da role, a chamada falha antes de conectar. Na execução real, a aprovação é conferida sobre o plano completo.

### Actions via MCP

Defina `config.mcp.enabled: true` no `config.yaml` do perfil e aprove cada action que deseja publicar. Em um terminal, revise os alvos e confirme a aprovação.

```bash
SCCONFIG=/caminho/do/perfil sc ai action enable linux.health --mcp
codex mcp add sshcontrol --env SCCONFIG=/caminho/do/perfil -- /caminho/do/sc ai mcp --instance codex-desktop
```

O cliente inicia `sc ai mcp` como subprocesso e se comunica por `stdio`. Cada action aprovada aparece como uma ferramenta, por exemplo `sc.linux.health`. Se mudar o vínculo de uma action já publicada, revise o novo plano com `sc ai action enable <id> --mcp`. Com o YAML da action intacto, a próxima chamada usa o vínculo reaprovado na mesma conexão.

Para consultar apenas `dns` no exemplo anterior, o cliente passa `{"hosts":["dns"]}` à ferramenta. O campo é opcional e aceita uma lista de aliases distintos. Se o YAML da action já define um parâmetro inteiro chamado `hosts`, o filtro aparece como `_sc_hosts` no esquema MCP.

Reconecte o cliente para descobrir actions novas ou definições YAML alteradas, inclusive mudanças no campo `command`. Um vínculo ainda sem aprovação para MCP, uma revogação ou o desligamento do MCP no perfil bloqueiam novas chamadas, inclusive a partir de uma listagem em cache.

#### Diagnóstico e reconexão

Configure o cliente para executar `/caminho/do/sc ai mcp start --instance codex-desktop`. A forma `sc ai mcp --instance codex-desktop` também funciona. No Codex Desktop, adicione cada argumento em um campo separado. O servidor em primeiro plano fica à espera do cliente via stdio.

```bash
sc ai mcp status --instance codex-desktop
sc ai mcp logs --instance codex-desktop
sc ai mcp logs --pid 12345
sc ai mcp stop --pid 12345
```

Use o mesmo perfil que o cliente seleciona por `SCCONFIG`. O status mostra o PID, o rótulo, a versão, o build, o executável e se o cliente concluiu a negociação. O log por sessão fica em `logs/mcp/` no perfil e registra inicialização, consultas da lista de ferramentas, estados de execução e encerramento. Os registros permanecem disponíveis após a sessão fechar e omitem argumentos, credenciais e saídas remotas.

Ao substituir o executável no disco, reconecte o MCP no cliente para carregar o novo build. O cliente abre cada conexão com um processo próprio. Se houver várias sessões com o mesmo rótulo, use o PID mostrado pelo status para encerrar somente a sessão escolhida. Sessões abertas com builds anteriores a estes comandos precisam ser reconectadas pelo cliente para aparecer no status.

### Instalar a skill sshcontrol

`sc ai skill` imprime um único `SKILL.md` com as instruções, referências e exemplos. Confira se o `sc --help` lista `ai` para confirmar a versão do binário no PATH. A exportação pode ser feita de qualquer diretório.

**Codex**

```bash
skill_dir="$HOME/.agents/skills/sshcontrol"
mkdir -p "$skill_dir" &&
  skill_tmp="$(mktemp "$skill_dir/.sc-skill.XXXXXX")" &&
  sc ai skill > "$skill_tmp" &&
  mv -f "$skill_tmp" "$skill_dir/SKILL.md"
```

[Localização das skills do Codex](https://developers.openai.com/codex/skills)

**Claude Code** (opcional)

Use os mesmos comandos com `skill_dir="$HOME/.claude/skills/sshcontrol"`. [Skills no Claude Code](https://code.claude.com/docs/en/skills)

No Codex, peça “$sshcontrol, crie o YAML de uma action que consulta uptime dos hosts Linux com a tag lab. Valide o YAML e mostre a prévia dos alvos.” No Claude Code, use `/sshcontrol` com o mesmo pedido. O agente pode preparar e validar a definição localmente e usar `sc ai action run <id> --dry-run --json` para mostrar o plano quando houver um vínculo no perfil. A execução remota depende de aprovação.

A [skill deste repositório](.agents/skills/sshcontrol/SKILL.md) inclui um exemplo OpenShift com definição portátil, vínculo local e amostra para testar o destaque de CPU offline.

Os [exemplos de referência deste repositório](catalog/README.md) incluem definições para Linux e OpenShift, com vínculos fictícios e amostras offline. Para contribuir com uma action criada no seu perfil, siga o guia do [catálogo público](https://github.com/alexeiev/sshcontrol-mcp#contribuir).

### Exemplo de Configuração

```yaml
schema_version: 1
config:
  default_user: ubuntu
  auto_create: false          # Se true, salva hosts não cadastrados automaticamente
  mcp:
    enabled: false
  dir_cp_default: ~/sshControl  # Diretório padrão para downloads via 'sc cp down'
  proxy: "192.168.0.1:3128"  # IP:PORT do proxy HTTP/HTTPS/FTP na máquina local
  proxy_port: 9999            # Porta local no host remoto para acessar o proxy
  users:
    - name: ubuntu
      ssh_keys:
        - ~/.ssh/id_rsa
        - ~/.ssh/id_ed25519
    - name: admin
      ssh_keys:
        - ~/.ssh/admin_key
  jump_hosts:
    - name: production-jump
      host: jump.production.example.com
      user: ubuntu
      port: 22
      local_port_socks: 4000      # Porta local do proxy SOCKS5 usada pelo 'sc tunnel' (opcional, padrão: 4000)
      routes:                     # Rotas criadas pelo 'sc tunnel' para alcançar o jump host (opcional, requer sudo)
        gateway: ""               # Equipamento que alcança a rede do jump host (ex: 192.168.1.36)
        networks: []              # Redes em CIDR (ex: [10.0.0.0/8]). Só aplica com gateway e networks preenchidos
    - name: staging-jump
      host: 10.20.0.10            # Alcançável apenas pela rota abaixo
      user: ubuntu
      port: 22
      local_port_socks: 4001      # Porta diferente para poder abrir os dois tunnels ao mesmo tempo
      routes:
        gateway: 192.168.1.36     # Ex.: a VPN do staging está conectada em outra máquina da rede
        networks: [10.20.0.0/16]

hosts:
  - name: webserver
    host: 192.168.1.50
    port: 22
    tags:
      - web
      - production
  - name: database
    host: 192.168.1.51
    port: 22
    tags:
      - db
      - production
  - name: app-server
    host: 10.0.1.100
    port: 22
    tags:
      - app
      - production
  - name: staging-web
    host: 10.0.2.50
    port: 22
    tags:
      - web
      - staging
```

## Uso

### Modo Interativo (TUI)

```bash
# Abre menu interativo
sc

# Menu com usuário específico (config.users[]), por nome ou índice
sc -u admin
sc -u2

# Menu com Jump Host
sc -j production-jump

# Menu com Proxy via SSH Reverso
sc -p
```

### Conexão Direta

```bash
# Conecta a host configurado
sc webserver

# Conecta a IP diretamente
sc 192.168.1.50

# Especifica usuário e porta
sc ubuntu@192.168.1.50:2222

# Via jump host (por nome)
sc -j production-jump webserver

# Via jump host (por índice)
sc -j 1 webserver

# Com proxy reverso habilitado
sc -p webserver

# Com jump host e proxy
sc -j production-jump -p webserver
```

### Execução de Comandos

**Host único**:
```bash
# Em host configurado
sc -c "uptime" webserver

# Em IP direto
sc -c "df -h" 192.168.1.50

# Com jump host
sc -j production-jump -c "systemctl status nginx" app-server

# Com senha vinda da variável de ambiente SCPW (sem prompt)
export SCPW='minha-senha'
sc -P -c "uptime" webserver
```

**Múltiplos hosts**:
```bash
# Em vários hosts configurados
sc -c "uptime" -l web1 web2 web3

# Mistura de hosts e IPs
sc -c "free -h" -l webserver 192.168.1.50 ubuntu@192.168.1.51

# Lendo hosts de um arquivo texto
sc -c "uptime" -l lista.txt

# Combina arquivo, tags e hosts na mesma execução
sc -c "hostname" -l lista.txt @web 10.10.10.10

# Via jump host
sc -j 1 -c "df -h" -l db1 db2 db3

# Solicitando senha antecipadamente (útil para automações)
sc -a -c "hostname" -l web1 web2 web3
```

O arquivo informado em `-l` pode conter hosts separados por vírgula, ponto e vírgula ou um por linha. Também é possível misturar aliases do `config.yaml`, IPs, conexões diretas como `user@host:porta` e tags (`@tag`) no mesmo arquivo.

**Usando Tags** (prefixo `@`):
```bash
# Executar em todos os hosts com tag "web"
sc -c "uptime" -l @web

# Executar apenas nos hosts que possuem TODAS as tags (interseção)
sc -c "df -h" -l @web @production

# Combinar tags com hosts específicos
sc -c "hostname" -l @production server1 192.168.1.100

# Com jump host
sc -j 1 -c "systemctl status nginx" -l @web
```

**Controle de Autenticação**:
```bash
# Sem -a/-P em múltiplos hosts: usa só chaves/agent, nunca pede senha (ideal para automações)
sc -c "uptime" -l web1 web2 web3

# Com -a: solicita senha uma vez antes de executar (quando chaves não estão instaladas)
sc -a -c "uptime" -l web1 web2 web3

# Com -P: usa a senha da variável SCPW, sem prompt (CI/CD, scripts)
SCPW="$SENHA" sc -P -c "uptime" -l web1 web2 web3
```

Veja a tabela completa em [Autenticação](#autenticação).

### Cópia de Arquivos (SFTP)

**Download de arquivos do servidor remoto**:
```bash
# Baixa arquivo para diretório padrão (dir_cp_default do config)
sc cp down webserver /var/log/app.log

# Baixa arquivo para diretório específico
sc cp down webserver /var/log/app.log ./logs/

# Baixa diretório recursivamente
sc cp down -r webserver /etc/nginx/ ./nginx-backup/

# Com jump host
sc cp down -j 1 db-prod /backup/dump.sql ./

# Usando ~ para home do usuário remoto
sc cp down webserver ~/app/config.yaml ./
```

**Upload de arquivos para servidor(es)**:
```bash
# Envia para o home do usuário remoto (~)
sc cp up ./config.yaml webserver

# Envia para diretório específico
sc cp up ./config.yaml /etc/app/ webserver

# Envia para múltiplos hosts em paralelo
sc cp up -l web1 web2 web3 ./script.sh /opt/scripts/ 

# Envia usando arquivo texto com a lista de hosts
sc cp up -l lista.txt ./script.sh /opt/scripts/

# Combina arquivo, tags e hosts na mesma chamada
sc cp up -l lista.txt @web app1 ./deploy.sh /opt/app/

# Envia diretório recursivamente
sc cp up -r ./dist/ /var/www/html/ webserver

# Com jump host e múltiplos hosts
sc cp up -l app1 app2 -j prod-jump ./app.jar /opt/app/

# Usuário de índice 1 e jump host de índice 2, antes do subcomando
sc -j2 -u1 cp up /tmp/test.up 100.64.2.11

# Usando tags
sc cp up -l @web ./deploy.sh /opt/
```

**Flags do comando cp**:
- `-r, --recursive`: Copia diretórios recursivamente
- `-l, --list`: Envia para múltiplos hosts (apenas `up`)
- `-j, --jump <jump>`: Usa jump host
- `-u, --user <user>`: Usa usuário específico (nome ou índice)
- `-a, --ask-password`: Solicita senha antes
- `-P, --env-password`: Usa a senha da variável de ambiente `SCPW`
- `-v, --verbose`: Modo debug (informações detalhadas da conexão)

O envio recursivo de diretórios aceita apenas arquivos regulares e diretórios. Links simbólicos interrompem a cópia.

As flags de conexão (`-u`, `-j`, `-a`, `-P`, `-v` e `-i`) podem ser usadas antes ou depois do subcomando SSH. As opções próprias de cópia ficam após `cp`: `sc cp -r up ...`; `-l` deve ficar após `up`: `sc cp up -l ...`.

Em `cp up`, `cp down` e `port-forward`, um IP ou hostname sem `usuario@` mantém o usuário escolhido por `-u`, por `default_user` ou pelo primeiro usuário configurado. Quando o destino inclui `usuario@host`, esse usuário explícito tem prioridade. No `tunnel`, `-u` sobrepõe o usuário do jump host.

### Saída das operações

Comandos remotos e transferências usam o mesmo template: cabeçalho da operação, detalhes do jump host quando usado, blocos com o usuário efetivamente utilizado em cada host, `✅` ou `❌` e resumo de sucessos, falhas e duração total. Comandos mostram o exit code; cópias mostram o tempo por host e o caminho transferido.

```text
🚀 Enviando /tmp/test.up para 2 host(s)
   via Jump Host: backup-jump (ubuntu@192.168.1.203:22)

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
✅ User: ubuntu Host: 100.64.2.11 (Tempo: 0.8s)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Caminho: /tmp/test.up (46B)

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
✅ User: ubuntu Host: 100.64.2.12 (Tempo: 0.8s)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Caminho: /tmp/test.up (46B)

━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
📊 Resumo: 2 sucesso(s), 0 falha(s), 2 total | ⏱️  Tempo: 0.80s
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
```

As cópias na CLI exibem os resultados ao terminar, sem linhas de progresso intercaladas. Comandos remotos únicos mantêm stdout e stderr em tempo real e mostram o relatório final em seguida. Sessões interativas e logs de tráfego continuam em tempo real; os painéis de port forwarding e tunnels usam os mesmos separadores.

### Verificação das chaves dos servidores SSH

O sshControl valida a identidade dos servidores e dos jump hosts usando `~/.ssh/known_hosts`, no formato OpenSSH. Esse arquivo é compartilhado com o SSH convencional e permanece no mesmo caminho quando `SCCONFIG` seleciona outro perfil.

Na negociação da chave, prioriza os algoritmos já cadastrados para aquele host. Para servidores novos, prefere Ed25519, com alternativas ECDSA e RSA/SHA-2 quando necessário, seguindo a preferência do OpenSSH entre os algoritmos suportados. Assim, entradas Ed25519 criadas pelo OpenSSH e entradas ECDSA já salvas pelo `sc` continuam válidas. A escolha é independente para o destino e para o jump host.

- Chave conhecida: conecta normalmente.
- Servidor desconhecido: aceita e salva a chave automaticamente, exibindo seu fingerprint. Funciona também sem terminal, em execução ou upload em lote e em túneis em background.
- Chave diferente da cadastrada: recusa a conexão por padrão.

Após verificar a identidade do servidor, use a flag global `-i, --ignore-host-key` para permitir uma chave divergente somente naquela execução:

```bash
sc -i webserver
sc --ignore-host-key -c "uptime" -l @web
sc cp down -i webserver /var/log/app.log ./
sc port-forward --ignore-host-key db-server 3307:3306
sc tunnel --ignore-host-key -j 1
```

A flag vale para o destino e para o jump host. A divergência continua sendo exibida como aviso, e a chave registrada não é substituída. Ela não ignora chaves revogadas ou certificados inválidos. Para uma troca permanente, confira o fingerprint por um canal confiável e remova a entrada antiga do `known_hosts`; a próxima conexão cadastrará a nova chave automaticamente.

### Modo Debug (Verbose)

Use a flag `-v` para exibir informações detalhadas da conexão, útil para diagnosticar problemas de autenticação, rede ou configuração:

```bash
# Conexão direta com debug
sc -v webserver

# Comando remoto com debug
sc -v -c "uptime" webserver

# Com jump host
sc -v -j 1 webserver

# Múltiplos hosts
sc -v -c "uptime" -l @web

# SFTP com debug
sc cp down -v webserver /var/log/app.log ./

# Port forward com debug
sc port-forward -v webserver 8080:80
```

**Exemplo de saída** (trecho):
```
[DEBUG] Iniciando conexão interativa
[DEBUG] Usuário: ubuntu
[DEBUG] Host: 192.168.1.50:22
[DEBUG] Criando configuração SSH...
[DEBUG] Chave SSH: /home/voce/.ssh/id_rsa ... OK
[DEBUG] Chave SSH: /home/voce/.ssh/id_ed25519 ... falha ao ler arquivo: open /home/voce/.ssh/id_ed25519: no such file or directory
[DEBUG] SSH_AUTH_SOCK: /tmp/ssh-XXXXabc/agent.1234
[DEBUG] SSH Agent: disponível
[DEBUG] Senha: interativa (será solicitada se necessário)
[DEBUG] Métodos de autenticação: [publickey (1 chave(s)), agent, password (interativa)]
[DEBUG] Conectando diretamente a 192.168.1.50:22...
[DEBUG] Conexão direta estabelecida
[DEBUG] Conexão SSH estabelecida com sucesso
[DEBUG] Chave pública carregada: /home/voce/.ssh/id_rsa.pub
[DEBUG] Verificando instalação de 1 chave(s) pública(s) no servidor...
[DEBUG] Todas as chaves públicas configuradas já estão instaladas no servidor
[DEBUG] Criando sessão SSH...
[DEBUG] Solicitando PTY (xterm-256color, 120x40)
[DEBUG] Iniciando sessão interativa...
```

### Comandos Úteis

```bash
# Listar usuários, jump hosts e servidores cadastrados (com índices)
sc -s

# Listar apenas os usuários com seus índices
sc -s @users

# Listar servidores filtrados por tag
sc -s @ansible
sc -s @production
sc -s @web @production   # hosts com as duas tags

# Verificar versão
sc -V
sc --version

# Atualizar para versão mais recente
sc update
# Ou com sudo se instalado em /usr/local/bin
sudo sc update

# Port forward (túnel SSH)
sc port-forward webserver 8080:80

# Manual completo com exemplos detalhados
sc man

# Ajuda rápida
sc --help
```

## Características Detalhadas

### Auto-Instalação de Chaves SSH

O sshControl automatiza a instalação de chaves públicas SSH nos servidores remotos, eliminando a necessidade de usar `ssh-copy-id` manualmente.

**Como Funciona**:

1. **Validação**: Ao conectar, verifica se os arquivos `.pub` existem para as chaves privadas do usuário em uso (apenas o usuário efetivo da conexão)
2. **Após autenticar**: Em toda conexão bem-sucedida (senha, chave ou agent), automaticamente:
   - Lê os arquivos `.pub` de **todas** as chaves configuradas para o usuário
   - Compara via SFTP o material público das chaves do `~/.ssh/authorized_keys`, preservando as opções e os comentários das entradas já registradas
   - Adiciona apenas as chaves ausentes, sem executar comandos no shell remoto
3. **Próximas Conexões**: Autentica automaticamente via chave SSH (sem senha)

A instalação é silenciosa: nada é exibido quando dá certo. Use `-v` para acompanhar (`Instalando 1 chave(s) pública(s) ausente(s)...`). Se a instalação falhar, a conexão continua normalmente (em conexões a um único host, um aviso é exibido).

**Exemplo Prático**:

```bash
# Primeira vez conectando ao servidor (sem chave instalada)
sc -a webserver
# Password for ubuntu@192.168.1.50: ********
# (a chave pública é instalada em ~/.ssh/authorized_keys e a sessão abre)

# Próximas conexões já usam a chave (sem senha)
sc webserver
# 🔗 Conectando...
#    ubuntu@192.168.1.50 (key: /home/voce/.ssh/id_rsa)
```

**Avisos**:

Se o arquivo `.pub` não existir, você verá um aviso:
```
⚠️  Aviso: Chave pública não encontrada para usuário 'ubuntu': ~/.ssh/id_rsa.pub (auto-instalação desabilitada)
```

**Importante**:
- Funciona em **modo interativo**, **modo direto** e **múltiplos hosts**
- Requer autenticação bem-sucedida primeiro (senha, agent, etc.)
- Não sobrescreve chaves existentes, apenas adiciona
- Define permissões corretas automaticamente (700 para `.ssh`, 600 para `authorized_keys`)

### Tags para Hosts

Organize seus hosts em grupos usando tags para facilitar a execução de comandos em lote.

**Configuração**:

```yaml
hosts:
  - name: web1
    host: 192.168.1.10
    port: 22
    tags: 
      - web
      - production
      - nginx
  - name: web2
    host: 192.168.1.11
    port: 22
    tags: 
      - web
      - production
      - nginx
  - name: db-master
    host: 192.168.1.20
    port: 22
    tags: 
      - db
      - production
      - mysql
  - name: db-replica
    host: 192.168.1.21
    port: 22
    tags: 
      - db
      - production
      - mysql
  - name: staging-web
    host: 10.0.1.10
    port: 22
    tags: 
      - web
      - staging
```

**Uso com Tags**:

```bash
# Executar em todos os hosts com tag "web"
sc -c "nginx -t" -l @web

# Executar apenas nos hosts que têm as duas tags (interseção)
sc -c "df -h" -l @web @production

# Combinar tags com hosts específicos
sc -c "uptime" -l @production monitoring-server

# Apenas hosts de produção
sc -c "systemctl status nginx" -l @production

# Reiniciar MySQL em todos os servidores de banco
sc -c "systemctl restart mysql" -l @mysql
```

**Filtro na TUI**:

No modo interativo, pressione `/` e digite o nome de uma tag para filtrar os hosts:

```
> production
```

Mostrará apenas hosts que possuem a tag "production".

Vários termos separados por espaço são combinados (todos devem coincidir). Use `@tag` para exigir a tag exata:

```
> @web @production
```

**Listagem e Filtro por Tags**:

O comando `sc -s` exibe as tags de cada host. Use `sc -s @tag` para filtrar:

```bash
# Lista todos os servidores
sc -s

# Lista apenas servidores com tag "web"
sc -s @web

# Lista apenas servidores com tag "production"
sc -s @production

# Lista apenas servidores que possuem as tags "web" E "production"
sc -s @web @production
```

> Ao informar mais de uma tag (em `sc -s`, `-l`, `sc cp up -l` ou dentro de arquivos de lista), apenas os hosts que possuem **todas** as tags são selecionados. Hosts informados diretamente (nome, IP ou `user@host:porta`) continuam sendo sempre incluídos.

Exemplo de saída:
```
📋 Servidores com tag 'web':
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
Nome                 Host:Porta                Tags
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
web1                 192.168.1.10:22           web, production, nginx
web2                 192.168.1.11:22           web, production, nginx
```

**Casos de Uso**:

1. **Ambientes**: Separe hosts por ambiente (`production`, `staging`, `development`)
2. **Serviços**: Agrupe por tipo de serviço (`web`, `db`, `cache`, `queue`)
3. **Aplicações**: Identifique a aplicação (`nginx`, `mysql`, `redis`)
4. **Regiões**: Organize por localização (`us-east`, `eu-west`, `sa-east`)

### Auto-Criação de Hosts

O sshControl pode salvar automaticamente hosts não cadastrados no arquivo de configuração. Isso é útil para manter um registro de todos os servidores que você acessa.

**Configuração**:

```yaml
config:
  auto_create: true  # Habilita auto-criação de hosts
```

**Como Funciona**:

1. Quando você conecta a um host não cadastrado (por IP ou hostname direto)
2. Se `auto_create: true`, o host é salvo automaticamente após conexão bem-sucedida
3. O host recebe a tag `autocreated` para identificação
4. Uma mensagem é exibida solicitando que você finalize a configuração

**Exemplo**:

```bash
# Conecta a um host não cadastrado
sc 192.168.1.100

# Após a sessão SSH, se auto_create estiver habilitado:
# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
# ✅ Host adicionado automaticamente ao config.yaml:
#    name: 192.168.1.100
#    host: 192.168.1.100
#    port: 22
#    tags: [autocreated]
#
# 📝 Finalize a configuração do host editando o arquivo:
#    ~/.sshControl/config.yaml
# ━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
```

**Comportamento da Tag `autocreated`**:

- Hosts com esta tag **NÃO aparecem** no menu interativo (TUI)
- Hosts **aparecem normalmente** na listagem `sc -s`
- Você pode executar comandos usando `@autocreated`:
  ```bash
  sc -c "uptime" -l @autocreated
  ```
- Após configurar o host (adicionar nome amigável, outras tags), remova a tag `autocreated`

**Múltiplos Hosts**:

A auto-criação também funciona em modo múltiplos hosts:

```bash
sc -c "hostname" -l 192.168.1.10 192.168.1.11 192.168.1.12

# Após execução bem-sucedida, todos os hosts novos são salvos
```

### Jump Hosts

Configure múltiplos jump hosts e use-os por nome ou índice:

```yaml
config:
  jump_hosts:
    - name: production-jump  # índice 1
      host: bastion1.prod.com
      user: ubuntu
      port: 22
    - name: staging-jump     # índice 2
      host: bastion.staging.com
      user: ubuntu
      port: 22
      local_port_socks: 4001 # opcional: porta do proxy SOCKS5 (ver "Tunnel SOCKS5")
```

```bash
# Por nome
sc -j production-jump webserver

# Por índice
sc -j 1 webserver
```

### Usuários por Nome ou Índice

Assim como os jump hosts, os usuários de `config.users` podem ser escolhidos pelo nome ou pelo índice (1-based). Um valor só é tratado como índice quando é inteiramente numérico (`2fa` é resolvido como nome).

```bash
# Lista os usuários com seus índices
sc -s @users

# Por nome
sc -u admin webserver

# Por índice (com ou sem espaço)
sc -u 2 webserver
sc -u2 webserver
```

### Proxy Reverso

O sshControl permite compartilhar um proxy HTTP/HTTPS/FTP da sua máquina local com hosts remotos através de um tunnel SSH reverso. Isso é útil quando hosts remotos não têm acesso direto à internet mas precisam acessar recursos externos.

**Configuração do Proxy**:

```yaml
config:
  proxy: "192.168.0.1:3128"  # Endereço do proxy na máquina local
  proxy_port: 9999            # Porta que será aberta no host remoto
```

**Como Usar**:

```bash
# Conectar com proxy habilitado
sc -p webserver

# Com jump host e proxy
sc -j production-jump -p app-server

# Modo interativo com proxy
sc -p
```

**No Host Remoto**:

Após conectar com `-p`, configure as variáveis de ambiente para usar o proxy:

```bash
export https_proxy=http://127.0.0.1:9999
export http_proxy=http://127.0.0.1:9999
export ftp_proxy=http://127.0.0.1:9999

# ou apenas
export {https,http,ftp}_proxy=http://127.0.0.1:9999

# Testar
curl -I http://google.com
```

**Importante**:
- O tunnel permanece ativo durante toda a sessão SSH
- Com jump host, o proxy é configurado apenas no host final (target), não no jump host
- O proxy deve estar acessível a partir da máquina onde você executa o `sc`

### Port Forward (Túnel SSH)

O sshControl permite encaminhar uma porta local para uma porta remota através de um túnel SSH, similar ao `kubectl port-forward` ou `ssh -L`.

**Sintaxe**:

```bash
sc port-forward [flags] <host> <local_port:remote_port>
```

**Exemplos**:

```bash
# Encaminha porta local 8080 para porta remota 80
sc port-forward webserver 8080:80

# Acessa MySQL remoto (3306) via porta local 3307
sc port-forward db-server 3307:3306

# Via jump host
sc port-forward -j production-jump db-prod 5433:5432

# Com usuário específico
sc port-forward -u deploy app-server 9000:8080

# Solicita senha antes de conectar
sc port-forward -a webserver 8080:80

# Autoriza conexões pela interface local com o endereço escolhido
sc port-forward --bind 192.168.1.10 webserver 8080:80
```

**Características**:

- **Logs em tempo real**: Mostra cada conexão com origem e bytes enviados/recebidos
- **Estatísticas da sessão**: Ao encerrar (Ctrl+C), exibe total de conexões e bytes
- **Escuta apenas em `127.0.0.1` por padrão**: use `--bind <IP>` para escolher outro endereço de escuta, como o IP de uma interface de rede
- **Suporte completo**: Jump hosts (`-j`), usuário específico (`-u`), senha (`-a` ou `-P`), debug (`-v`)

**Exemplo de saída**:

```
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━
🚇 Port Forward Ativo
   Local:  127.0.0.1:8080
   Remoto: 127.0.0.1:80 (via 192.168.1.50)
━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━━

Pressione Ctrl+C para encerrar...

📋 Log de conexões:
────────────────────────────────────────────────────────────────
[14:32:15] #1 ✅ Conexão de 127.0.0.1:52341
[14:32:18] #1 🔚 Encerrada (↑1.2 KB ↓4.5 KB)
[14:33:01] #2 ✅ Conexão de 127.0.0.1:52342
...
```

**Casos de Uso**:

1. **Acesso a bancos de dados**: Conecte-se a MySQL/PostgreSQL remotos via localhost
2. **APIs internas**: Acesse APIs que só estão disponíveis na rede interna
3. **Dashboards**: Acesse interfaces web de monitoramento (Grafana, Kibana, etc.)
4. **Debug**: Conecte debuggers a aplicações remotas

### Tunnel SOCKS5 (Proxy via Jump Host)

O comando `sc tunnel` abre um tunnel SSH com um jump host e disponibiliza um proxy **SOCKS5** local. Use um cliente SOCKS5 com suporte a autenticação por usuário e senha para acessar a rede remota pelo jump host.

**Sintaxe**:

```bash
sc tunnel -j <jump_host> [flags]
```

**Exemplos**:

```bash
# Abre o tunnel em background via jump host de índice 1 (localhost:4000)
sc tunnel -j 1

# Usa o jump host pelo nome e uma porta local específica
sc tunnel -j production-jump --port 5000

# Roda em foreground mostrando o tráfego (Ctrl+C encerra)
sc tunnel -j 1 -v

# Solicita senha / usa senha da variável SCPW / usa outro usuário
sc tunnel -j 1 -a
sc tunnel -j 1 -P
sc tunnel -j 1 -u devops

# Lista os tunnels ativos
sc tunnel status

# Encerra o tunnel de um jump host, ou todos
sc tunnel stop -j 1
sc tunnel stop
```

**Porta local do proxy** (em ordem de prioridade):

1. Flag `--port`
2. Campo `local_port_socks` do jump host no `config.yaml`
3. Padrão: `4000`

```yaml
config:
  jump_hosts:
    - name: production-jump
      host: bastion1.prod.com
      user: ubuntu
      port: 22
      local_port_socks: 4000   # opcional
```

**Configurando o cliente SOCKS5**

- Configure o proxy em `127.0.0.1` na porta `4000` (ou na porta escolhida).
- Use o usuário `sc` e a senha no arquivo privado indicado ao abrir o tunnel, tanto em foreground quanto em background. O arquivo fica acessível ao usuário local e é removido quando o tunnel encerra normalmente.
- Configure o cliente para resolver nomes pelo proxy, no jump host. Com curl, passe o caminho indicado na abertura do tunnel a `--config`.

```bash
curl --config /caminho/para/socks5-sessao.conf https://ifconfig.me
```

**Características**:

- **Background por padrão**. O comando retorna assim que o tunnel está aberto. Novos logs ficam em `~/.sshControl/logs/tunnels/<jump>.log`. Logs históricos ficam onde foram gravados.
- **Foreground com `-v`**: exibe cada conexão (origem → destino, bytes e duração) e estatísticas ao encerrar
- **Escuta apenas em `127.0.0.1`**: o proxy não fica exposto para outras máquinas da rede
- **Keepalive**: a conexão SSH é mantida ativa; se cair, o tunnel é encerrado e o `sc tunnel status` deixa de listá-lo
- **Um tunnel por jump host**: tentar abrir outro no mesmo jump host informa o tunnel já ativo
- **Autenticação SSH**: em background use uma chave SSH, `-a` ou `-P` para autenticar no jump host. A senha do proxy pertence apenas à sessão SOCKS5.

**Rotas para alcançar o jump host**:

Quando o jump host só é alcançável através de outro equipamento da rede local (ex.: a VPN está conectada em outra máquina), configure `routes` no jump host. Com `gateway` e `networks` preenchidos, o `sc tunnel` cria as rotas antes de abrir o tunnel e as remove quando ele é encerrado.

```yaml
config:
  jump_hosts:
    - name: main-jump
      host: 10.177.165.25
      user: ubuntu
      port: 22
      local_port_socks: 4000
      routes:
        gateway: 192.168.1.36      # Equipamento que alcança a rede do jump host
        networks: [10.0.0.0/8]     # Redes em CIDR (um IP sem máscara vira /32)
```

- Os comandos usados são `route -n add -net <rede> <gateway>` (macOS) e `ip route add <rede> via <gateway>` (Linux), executados com `sudo` (a senha do sudo pode ser solicitada)
- Rotas que já existiam antes do tunnel são mantidas e **não** são removidas no encerramento
- Se alguma rota falhar, as já criadas são desfeitas e o tunnel não é aberto; o mesmo vale se a conexão SSH falhar
- `sc tunnel stop` remove as rotas; em foreground (`-v`), elas são removidas ao pressionar Ctrl+C
- Se o tunnel cair sozinho, ele tenta remover as rotas sem solicitar senha; se não conseguir, `sc tunnel status` mostra as rotas pendentes e `sc tunnel stop -j <jump>` as remove

### Autenticação

Ordem de tentativa de autenticação:
1. Chaves SSH (todas as chaves do usuário no config, em sequência)
2. SSH Agent (se disponível)
3. Senha (vinda de `-P`, de `-a` ou solicitada interativamente)

**Quando a senha é solicitada**:

| Modo | Sem `-a`/`-P` | Com `-a` | Com `-P` |
|------|---------------|----------|----------|
| Host único (`sc host`, `sc -c "..." host`) | Pedida no terminal se as chaves falharem | Pedida antes de conectar | Lida de `SCPW` |
| `sc cp` para um host e `sc port-forward` | Pedida no terminal se as chaves falharem | Pedida antes de conectar | Lida de `SCPW` |
| Múltiplos hosts (`-l`), incluindo `sc cp up -l` | Nunca pedida: só chaves e agent | Pedida uma vez, usada em todos os destinos | Lida de `SCPW` |
| `sc tunnel` em background | Nunca pedida | Pedida antes de abrir o tunnel | Lida de `SCPW` |

**Flag `-a` (`--ask-password`)**: solicita a senha antes de tentar conectar.

```bash
sc -a webserver
sc -a -c "uptime" -l web1 web2 web3
```

**Flag `-P` (`--env-password`)**: lê a senha da variável de ambiente `SCPW`, sem nenhum prompt. Tem precedência sobre `-a` e interrompe a execução com erro se `SCPW` não estiver definida ou estiver vazia. Disponível em todos os modos: conexão direta, comando único, múltiplos hosts, `sc cp`, `sc port-forward` e `sc tunnel`.

```bash
export SCPW='minha-senha'
sc -P -c "uptime" webserver
sc -P -c "df -h" -l @production
sc cp up -P -l @web ./deploy.sh /opt/
```

Quando `-j` seleciona um salto para chegar a outro servidor, `-a` e `-P` fornecem a senha do destino final. O salto usa suas próprias chaves e, quando a sessão permite prompts, pede uma senha separada se necessário. Em lote e com `-P`, configure chaves para autenticar no salto sem prompt. No `sc tunnel`, o jump host é o próprio destino e recebe a senha fornecida por `-a` ou `-P`.

**Casos de Uso**:

1. **Automações/Scripts**: prefira `-l`, que nunca abre prompt de senha (hosts sem chave falham e aparecem no resumo), ou `-P` com a senha em `SCPW`
   ```bash
   sc -c "uptime" -l web1 web2 web3        # só chaves/agent, sem prompt
   SCPW="$SENHA" sc -P -c "uptime" -l @web # CI/CD com senha de um secret
   ```
   > Em host único sem `-a`/`-P`, a senha é pedida no terminal se as chaves falharem, o que interrompe um loop como `for h in ...; do sc -c "uptime" $h; done`.

2. **Primeira Conexão**: Use `-a` quando as chaves ainda não estão instaladas
   ```bash
   # Solicita senha uma vez, instala as chaves, próximas conexões sem senha
   sc -a -c "hostname" -l server1 server2 server3
   ```

3. **Servidores Sem Chave**: Use `-a` (interativo) ou `-P` (automação)
   ```bash
   sc -a production-db
   ```

### Execução Paralela

O modo múltiplos hosts (`-l`) executa comandos simultaneamente:

```bash
sc -c "uptime" -l server1 server2 server3 server4
```

Exibe resultados organizados com:
- ✅ Sucesso ou ❌ Falha por host
- Exit code de cada comando
- Tempo total de execução
- Resumo com contadores

### Cópia de Arquivos (SFTP)

O sshControl permite transferir arquivos entre a máquina local e servidores remotos via SFTP.

**Configuração**:

```yaml
config:
  dir_cp_default: ~/sshControl  # Diretório padrão para downloads
```

**Download (`sc cp down`)**:

Baixa arquivos ou diretórios do servidor remoto para a máquina local.

```bash
# Sintaxe
sc cp down [flags] <host> <caminho_remoto> [destino_local]

# Se destino_local não for especificado, usa dir_cp_default do config
sc cp down webserver /var/log/app.log

# Baixar diretório recursivamente
sc cp down -r webserver /etc/nginx/ ./backup/
```

**Upload (`sc cp up`)**:

Envia arquivos ou diretórios para servidor(es) remoto(s).

```bash
# Sintaxe - Host único
sc cp up [flags] <arquivo_local> [destino_remoto] <host>

# Sintaxe - Múltiplos hosts (hosts vêm após -l)
sc cp up -l [flags] <hosts...> <arquivo_local> [destino_remoto]

# Se destino_remoto não for especificado, usa o home do usuário (~)
sc cp up ./config.yaml webserver

# Enviar para múltiplos hosts (hosts após -l)
sc cp up -l web1 web2 web3 ./script.sh /opt/

# Enviar diretório recursivamente
sc cp up -r ./dist/ /var/www/html/ webserver
```

**Características**:

- **Barra de progresso**: Exibe progresso em tempo real durante transferências
- **Múltiplos hosts**: Upload simultâneo para vários servidores com `-l`
- **Recursivo**: Copia diretórios completos com `-r`
- **Jump hosts**: Suporte total a conexões via bastion com `-j`
- **Expansão de `~`**: Detecta e corrige automaticamente a expansão do shell local

**Nota sobre `~`**:

Quando você usa `~` no caminho remoto, o shell local pode expandir para seu home local. O sshControl detecta isso automaticamente e converte para o home do usuário remoto:

```bash
# Mesmo que o shell expanda ~/logs para /Users/seu_usuario/logs,
# o sshControl converte para /home/ubuntu/logs no servidor
sc cp down webserver ~/logs/app.log ./
```

### Auto-Atualização

```bash
# Atualizar (pode precisar de sudo se instalado em /usr/local/bin)
sc update
# ou
sudo sc update
```

O comando:
1. Verifica a última versão no GitHub
2. Compara com a versão atual
3. Solicita confirmação do usuário
4. Baixa o binário apropriado para seu OS/arquitetura
5. Substitui o binário atual (com backup)
6. Confirma a atualização

**Nota**: Se o sshControl foi instalado em `/usr/local/bin`, você precisará usar `sudo sc update`. Se instalou em um diretório pessoal (como `~/.local/bin`), não precisa de sudo.

## Desenvolvimento

### Build Local

Use o binário compilado para testar mudanças durante o desenvolvimento.

```bash
make build-local
./bin/local/sc --help
./bin/local/sc --version
```

```bash
# Compila para Linux e macOS
make build

# Build com versão customizada
VERSION=v1.1.0 make build
```

### Qualidade e segurança na CI

O workflow `CI` executa testes Go, `golangci-lint` e `govulncheck` em pushes e PRs para `main` e `dev`. Nos PRs, a CI testa o resultado do merge com a base e verifica o diff.

- **Testes Go**: executa a suíte com o detector de condições de corrida (`-race`), compila o binário e verifica `--help` e `--version`. Publica `coverage.out` no artefato `go-coverage`. Os testes de SFTP usam servidores locais e arquivos temporários, e os testes da CLI verificam o usuário e a senha que chegam à autenticação SSH.
- **golangci-lint v2.15.0**: usa as regras de `.golangci.yml` (`errcheck`, `govet`, `ineffassign`, `staticcheck` e `unused`). Cada execução disponibiliza o relatório JSON completo no artefato `golangci-lint-report`. Os apontamentos existentes continuam visíveis; novas ocorrências nas linhas alteradas fazem o check falhar, comparando com a base do PR ou com o commit anterior ao push.
- **govulncheck v1.9.0**: consulta a base de vulnerabilidades do Go e falha quando encontra vulnerabilidades conhecidas alcançáveis pelo código. Também informa problemas em dependências que não parecem ser chamados pelo projeto.

O workflow **CodeQL** complementa esses checks com análise de segurança do código Go e dos workflows do GitHub Actions, usando as regras padrão. Ele executa em PRs e pushes para `main` e `dev`, semanalmente na branch padrão e sob demanda pela aba Actions. Os resultados ficam em **Security → Code scanning**, separados por linguagem.

O badge CodeQL mostra o status da execução na `main`; uma execução bem-sucedida ainda pode gerar alertas que precisam ser analisados e tratados.

Para executar localmente, use Go 1.26 com o patch mais recente e instale `golangci-lint` v2.15.0 pelos [binários oficiais](https://golangci-lint.run/docs/welcome/install/local/):

```bash
go test -race -coverprofile=coverage.out ./...
go tool cover -func=coverage.out

# Auditoria completa: retorna erro enquanto houver apontamentos existentes
golangci-lint run

# Apenas novas ocorrências em relação à base do PR (em um fork com upstream configurado)
git fetch upstream dev
golangci-lint run --new-from-rev=upstream/dev

go install golang.org/x/vuln/cmd/govulncheck@v1.9.0
govulncheck ./...
```

### Criar uma Release

Mantenedores publicam releases a partir de tags `v*` que apontam para commits já integrados em `main`. Pushes e PRs para `dev` executam apenas os workflows de validação.

```bash
# 1. Commite todas as mudanças
git add .
git commit -m "chore: Release v1.1.0"

# 2. Crie e envie a tag
git tag -a v1.1.0 -m "Release v1.1.0"
git push origin main
git push origin v1.1.0
```

O GitHub Actions automaticamente:
- Compila para todas as plataformas
- Cria arquivos tar.gz
- Gera checksums
- Publica a release

## Requisitos

- Go 1.26+ (para compilar; use o patch mais recente)
- Acesso SSH aos hosts desejados
- Git (para versionamento durante build)

## Licença

Este projeto é distribuído sob a licença GPL-3.0. Veja o arquivo [LICENSE](https://github.com/alexeiev/sshControl/blob/main/LICENSE) para mais detalhes.

## Contribuindo

Contribuições são bem-vindas! O [guia de contribuição](CONTRIBUTING.md) descreve como compilar e testar o binário localmente e como abrir e atualizar PRs destinados à branch `dev`.

### Contribuidores do catálogo

Obrigado a quem publica actions para a comunidade do sshControl.

| Autor | Actions publicadas |
| --- | --- |
| [@alexeiev](https://github.com/alexeiev) | [`linux.health`](https://github.com/alexeiev/sshcontrol-mcp/tree/main/catalog/linux.health), [`openshift.node_usage`](https://github.com/alexeiev/sshcontrol-mcp/tree/main/catalog/openshift.node_usage) |

## Changelog

Veja o [CHANGELOG.md](CHANGELOG.md) para o histórico detalhado de mudanças em cada versão.

## Suporte

Para reportar bugs ou solicitar features, abra uma [issue](https://github.com/alexeiev/sshControl/issues).
