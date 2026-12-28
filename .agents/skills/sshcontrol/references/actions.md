# Criar e validar actions YAML

Cada action tem um YAML portátil e um alvo lógico. O perfil resolve o alvo pelo arquivo `mcp_roles/<target>.yaml`. Mantenha aliases reais, endereços, nomes de contexto, credenciais e caminhos do ambiente fora da definição compartilhável. O plano pode compartilhar o alvo lógico com outras actions.

`sc ai action validate` aplica o esquema embutido e as regras semânticas com o binário que executará a action. Se estiver trabalhando no checkout do projeto, consulte o [JSON Schema v1](../../../../internal/actions/action-v1.schema.json) para detalhes de estrutura.

## Definição v1

| Campo | Como preencher |
| --- | --- |
| `schema_version` | Obrigatório. Use o inteiro `1`. |
| `id` | Obrigatório e único no perfil. Use `namespace.nome`. Cada segmento tem de 1 a 32 caracteres, começa com uma letra ASCII minúscula e usa letras minúsculas, dígitos e `_`. |
| `description` | Obrigatório e não vazio. Explique o que o comando faz, a unidade medida quando aplicável e os efeitos esperados. |
| `target` | Obrigatório. Nome lógico de 1 a 64 caracteres. Começa com letra ASCII minúscula e aceita letras minúsculas, dígitos, `_` e `-`. |
| `effect` | Opcional. Declare `read` para consultas e `write` para alterações. Os vínculos com `access` explícito exigem esse campo. |
| `command` | Obrigatório. Lista com um executável literal e seus argumentos separados. |
| `examples` | Opcional. Lista de pedidos não vazios em linguagem natural que ajudam a identificar a intenção. |
| `parameters` | Opcional. Mapa dos argumentos ajustáveis a cada chamada. |
| `timeout` | Opcional. De `1s` a `120s`, com padrão `30s`. Inclui fila de execução, conexão e comando. |
| `output` | Opcional. O padrão é `{format: text}`. Use `table` para uma saída com cabeçalho estável. |

Use um documento YAML por arquivo, com mapa na raiz, chaves conhecidas e exclusivas e sem âncoras ou aliases. Nomes de parâmetros, campos de saída e valores locais seguem `[a-z][a-z0-9_]{0,31}`.

### Argumentos

- Para cada parâmetro, declare `description`, `type: integer`, `min` e `max`. Os limites são inclusivos, em inteiros de 32 bits. Se declarar `default`, mantenha o valor entre os limites. Sem padrão, a chamada deve fornecer o valor.
- Depois do executável, cada item de `command` é um argumento literal ou uma referência `{parameter: nome}` ou `{binding: nome}`. A referência aceita exatamente uma fonte. `parameter` lê o valor validado da chamada e `binding` lê um texto de `values` no vínculo.
- A referência pode usar uma opção longa, por exemplo `{binding: kube_context, flag: "--context"}`, que produz `--context=valor` em um único argumento. Use `flag` se um parâmetro puder ser negativo ou se o valor local começar com hífen. O primeiro item sempre é um texto literal. Escreva os argumentos individualmente. O executor os serializa para o shell remoto.
- Um parâmetro pode servir exclusivamente para interpretar a saída. No piloto, `cpu_limit` compara os percentuais coletados e o `oc` só recebe os argumentos de coleta.

### Resultados

- `output.format: text` devolve a saída por host e aceita somente o campo `format`.
- `output.format: table` exige `fields` com pelo menos um campo. Cada campo declara `column` com o cabeçalho exato, sem espaços, e `type: string` ou `type: percent`. `percent` converte inteiros não negativos com o sufixo `%`. A lista opcional `missing` contém marcadores sem espaços que viram `null`, por exemplo `["<unknown>"]`.
- O parser usa a primeira linha não vazia como cabeçalho e separa células por espaços ou tabs. Use uma amostra representativa da versão da ferramenta remota. Cabeçalho incompatível ou ausência de linhas interpretáveis produz erro. Métricas ausentes ou linhas inválidas produzem resultado parcial quando sobram dados úteis.
- `output.highlight` é opcional em tabelas. Declare `field` apontando para um campo `percent`, `operator: greater_than` e `parameter` apontando para um inteiro declarado. O motor inclui `highlighted` em cada linha dessa tabela. A comparação é `>` e um valor `null` fica sem destaque. O nome de campo `highlighted` é reservado.

## Vínculo, plano e publicação

1. Salve a definição em `mcp/<id>.yaml` no perfil escolhido e rode `sc ai action validate <arquivo>`. Esse comando funciona offline e independe do perfil. Se houver uma amostra, repita com `--sample <arquivo>` e, quando necessário, `--param nome=valor`. Examine a saída mesmo quando a CLI retornar código `1` com status `partial`. A estrutura pode estar válida e a coleta simulada conter dados ausentes.
2. O vínculo local aceita um seletor. Use `host` para um alias do inventário, `hosts` para uma lista não vazia de aliases distintos e únicos no inventário ou `tags` para uma lista não vazia de tags que todos os hosts selecionados devem possuir. O mapa opcional `exclude` aceita `tags` e `hosts` como listas de texto. Um candidato sai da seleção se tiver qualquer tag de `exclude.tags` ou se seu alias estiver em `exclude.hosts`. `jump_host` referencia um salto configurado no perfil e `values` mapeia nomes de referências a textos não vazios. Confira os aliases das máquinas que rodam o comando, o salto quando necessário e os valores locais requeridos. Se faltar algum dado, peça o alias, as tags ou o valor específico antes de cadastrar o vínculo real.
3. Use `sc ai action list` para conferir vínculos e aprovações. Use `sc ai action run <id> --dry-run --json` com `--param nome=valor` quando necessário para ver o plano sem SSH ou aprovação. Esses comandos leem o perfil e podem prepará-lo ou migrar uma configuração antiga. Mostre o perfil, os alvos e exclusões, o usuário SSH, o salto quando houver, os argumentos, o prazo, o efeito declarado e o acesso do vínculo quando configurados.
4. `config.mcp.enabled` é a opção global do perfil, desligada por padrão. Com a opção ativa, o usuário ainda precisa revisar e confirmar `sc ai action enable <id> --mcp` no terminal. `sc ai action enable <id>` dá aprovação apenas para CLI. A execução de actions usa chaves privadas configuradas e exige a identidade do destino e do bastion em `known_hosts`.
5. O cliente inicia `sc ai mcp` via `stdio`. Se o vínculo ou os alvos de uma action publicada mudarem, o usuário pode reaprová-la com `sc ai action enable <id> --mcp`. O servidor usa o novo plano na próxima chamada quando a definição YAML continua igual. Reconecte o cliente após aprovar uma action nova ou alterar o YAML da action. Se o erro informar que a revisão já está aprovada, use a instância e o PID exibidos para identificar a conexão a renovar. `sc ai action disable <id>` revoga a aprovação local, inclusive para chamadas em cache. Use `sc ai action run <id> --json` quando o usuário autorizar executar pela CLI e houver aprovação válida.

Um vínculo `access: read_only` admite apenas actions com `effect: read`. `access: read_write` admite `effect: read` e `effect: write`. Sem `access`, actions sem `effect` e actions declaradas de leitura continuam válidas. A classificação é uma declaração da action. Use credenciais restritas no destino para impor a política sobre comandos e recursos reais. No OpenShift, confira as permissões do contexto configurado no vínculo.

Para uma chamada de leitura limitada a hosts específicos, selecione os aliases exatos do plano aprovado. No MCP, use `{"hosts":["ansible"]}`, ou `_sc_hosts` se a ferramenta já tiver um parâmetro inteiro chamado `hosts`. Na CLI, use `sc ai action run <id> --host ansible` e repita `--host` para cada alias. Considere `--dry-run --json` para verificar o filtro antes de conectar. Sem filtro, serão consultados todos os hosts do plano. Se o filtro for recusado, informe o erro ao usuário e preserve o escopo solicitado.

Se o cliente relatar que o transporte fechou, use `sc ai mcp status --instance <nome>` e `sc ai mcp logs --instance <nome>` com o mesmo `SCCONFIG` do cliente. O status mostra a versão, o caminho do executável e o estado da negociação. O log também pode ser consultado por `--pid`. O cliente inicia `sc ai mcp start --instance <nome>` por stdio. Depois de trocar o binário em disco, reconecte o MCP no cliente para carregar a nova versão. Quando o usuário pedir para encerrar uma sessão, confirme o PID no status e use `sc ai mcp stop --pid <pid>`.

## Piloto OpenShift com amostra

Use [a action](../assets/openshift.node_usage.yaml), [o vínculo de exemplo](../assets/mcp_roles/openshift-prod.yaml) e [a amostra](../assets/oc-top-nodes.txt). Substitua os aliases e o contexto de exemplo apenas no vínculo real. O contexto torna o cluster explícito no argumento `--context=...`. Confirme que o `oc` configurado para esse contexto consegue consultar as métricas no host escolhido.

Na skill exportada, salve os exemplos do apêndice nos caminhos `assets/...` indicados. Rode os comandos a partir da pasta que contém `assets/`, com o binário `sc` no PATH.

```bash
sc ai action validate assets/openshift.node_usage.yaml
sc ai action validate assets/openshift.node_usage.yaml --sample assets/oc-top-nodes.txt
sc ai action validate assets/openshift.node_usage.yaml --sample assets/oc-top-nodes.txt --param cpu_limit=81
```

O padrão de 80% destaca `worker-b` com 81%. `worker-a` tem exatamente 80% e fica sem destaque. `worker-c` tem métrica indisponível e a amostra retorna `partial`. Com limite de 81%, os três nós ficam sem destaque. Relate os nós retornados pela coleta e indique a amostra quando a saída for simulada.
