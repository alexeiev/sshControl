# 00. Configuração versionada do `sc`

O `sc` valida a versão de `config.yaml`, migra configurações antigas nos comandos da CLI que usam o inventário e prepara a raiz do perfil. O bloco `config.mcp` fornece a opção global para a [etapa de descoberta MCP](../03-mcp/README.md).

## Arquivos do perfil

```text
~/.sshControl/
├── config.yaml                      # inventário e opção global do MCP
├── mcp/                             # uma action portátil por arquivo
│   ├── linux.health.yaml
│   └── openshift.node_usage.yaml
└── mcp_roles/                       # um vínculo local por alvo lógico
    ├── linux-fleet.yaml
    ├── openshift-prod.yaml
    └── .approvals.yaml               # estado gerado pela CLI
```

O novo template inclui `schema_version` na raiz e `mcp.enabled` dentro da seção `config`. O trecho abaixo mostra apenas as chaves novas. Continuam valendo as demais opções em `config` e o inventário em `hosts`.

```yaml
schema_version: 1
config:
  mcp:
    enabled: false
```

`config.mcp.enabled` é booleano. Quando a opção ou o bloco `mcp` estiver ausente, o valor efetivo é `false`. Um valor explícito de tipo inválido produz um erro.

`SCCONFIG` passa a selecionar o **diretório** do perfil. Por exemplo, `SCCONFIG=~/perfis/prod` usa `~/perfis/prod/config.yaml`, `~/perfis/prod/mcp/` e `~/perfis/prod/mcp_roles/`. Se a variável estiver vazia, a raiz é `~/.sshControl/`. Caminhos relativos, `~/` e links para diretórios seguem a resolução normal do sistema de arquivos. A CLI monta a estrutura em uma raiz nova quando um comando precisa do perfil. A leitura do MCP continua sem criar arquivos.

Uma variável que ainda aponte para um arquivo existente gera erro antes de qualquer escrita. Para um `config.yaml` existente, o diagnóstico indica o diretório pai como novo valor de `SCCONFIG`. Para nomes personalizados, orienta o usuário a preparar o diretório do perfil com o arquivo chamado `config.yaml`. Perfis em raízes distintas têm inventários, actions, vínculos e aprovações próprios.

A entrega atualiza o manual e o README com a sintaxe de diretório e a transição do formato anterior. Se `config.yaml` for um link simbólico, a migração preserva o link e atualiza seu destino. O diretório do perfil continua determinando a localização de `mcp/` e `mcp_roles/`.

## Versão e migração

| `schema_version` no arquivo | Comportamento |
| --- | --- |
| Chave ausente | Formato legado, chamado internamente de v0. A CLI roda a migração v0 → v1 antes de usar o inventário. |
| Inteiro `1` | Formato atual. A leitura valida a versão e aplica os defaults em memória. |
| Inteiro maior que `1` | Versão futura. A operação informa que o binário precisa ser atualizado e deixa o arquivo intacto. |
| `0` explícito, valor negativo, tipo inválido ou valor nulo | Erro com indicação do campo. O arquivo fica intacto. |

- Verificar que o YAML contém um único documento com chaves únicas e validar a versão antes da leitura tipada e de qualquer gravação do arquivo existente. Registrar cada transição como uma migração explícita de uma versão para a seguinte e aplicar a cadeia necessária antes de publicar o resultado. O `schema_version` do `config.yaml` evolui independentemente da versão de cada action. A migração de configuração deixa os YAMLs do `mcp/` intactos.
- Na transição v0 → v1, reaproveitar os reparos de compatibilidade nos registros existentes, adicionar `schema_version: 1` e, quando a opção estiver ausente, `config.mcp.enabled: false`. Preservar valores explícitos, inclusive `true`, hosts, usuários, tags, rotas, chaves desconhecidas e comentários existentes. Os usuários, hosts e bastions de exemplo do template pertencem à criação de um perfil novo. A versão avança apenas quando o documento candidato inteiro é válido para o leitor do `sc`.
- Atualizar o documento em `yaml.Node` sob bloqueio por arquivo. Guardar os bytes originais em backup exclusivo no mesmo diretório, com permissões iguais ou mais restritivas. Validar o candidato e substituir o original atomicamente. Uma falha antes da substituição interrompe a operação com diagnóstico e mantém o original. A segunda execução sobre o arquivo já migrado mantém os mesmos bytes.
- Na gravação via `auto_create`, reler o documento atual sob o mesmo bloqueio e aplicar apenas a inclusão dos hosts novos, com deduplicação. O `SaveConfig` atual serializa uma struct e pode descartar comentários e chaves que não conhece. Um binário antigo também pode apagar os novos campos se gravar o arquivo. Documentar o uso do backup para voltar à versão anterior. [Inicialização](../../config/init.go) · [Migração atual](../../config/migrate.go) · [Persistência atual](../../config/config.go)

## Opção global e descoberta

- Com `config.mcp.enabled: false`, o subcomando `sc mcp` encerra com um diagnóstico em `stderr` antes de enumerar `mcp/`. Os fluxos existentes do `sc` e a CLI de actions mantêm suas permissões próprias.
- Com `config.mcp.enabled: true`, `sc mcp` valida o perfil e as definições diretamente em `mcp/`, no início da sessão. O servidor só anuncia actions com aprovação local para MCP. A CLI tradicional migra o legado automaticamente. O servidor `stdio` apenas lê a configuração e indica que um perfil legado deve passar primeiro por um comando da CLI que carrega o inventário, como `sc -s`.
- O servidor revalida o estado global antes de listar ou executar. Desligar o MCP bloqueia novas chamadas, inclusive a partir de uma lista em cache. As aprovações ficam guardadas e podem voltar a valer após religar o MCP e reconectar, desde que a definição e o plano continuem aprovados.

## Aceite

- Instalação nova cria a estrutura e a configuração v1 com MCP desligado. Configuração antiga sem versão migra automaticamente, inclusive em raiz selecionada por `SCCONFIG`. Uma segunda leitura não regrava o arquivo.
- Configuração futura, inválida ou migração interrompida deixa os bytes originais intactos. Backup restaura o documento legado. Testar permissões e `SCCONFIG` relativo, com `~/`, via link simbólico e apontando para um arquivo do formato anterior.
- Auto-criação direta e em lote preserva os novos campos, dados desconhecidos e comentários após migração. Testes de duas gravações concorrentes confirmam que cada inclusão é preservada.
- Com a opção global desligada, `sc mcp` faz zero leituras de `mcp/` e zero conexões. `sc action run` ainda pode ler `mcp/` e executar uma action aprovada para a CLI. MCP ligado com pasta vazia inicia com lista vazia. A troca entre diretórios de perfil isola a descoberta, os destinos e as habilitações.
