# 01. Contrato YAML das actions v1

Uma action descreve **o que executar, quais parâmetros aceita e como interpretar a saída**. O [perfil local](../00-configuracao-versionada/README.md) define onde executar e em quais interfaces a action está aprovada. A validação offline, a resolução do vínculo e a interpretação da saída estão disponíveis pelo [motor e pela CLI](../02-motor-cli/README.md).

| Arquivo | Finalidade | Compartilhamento |
| --- | --- | --- |
| `config.yaml` | Inventário, opções do `sc`, versão da configuração e `config.mcp.enabled` | Configuração local |
| `mcp/<id>.yaml` | Uma action portátil com sua própria versão | Arquivo que a skill cria e a comunidade compartilha |
| `mcp_roles/<target>.yaml` | Vínculo entre um alvo lógico e o inventário do perfil | Configuração local |
| `mcp_roles/.approvals.yaml` | Aprovações geradas pela CLI | Estado local do perfil |

O [JSON Schema da action v1](../../internal/actions/action-v1.schema.json) valida a estrutura depois de carregar o YAML. A referência abaixo define também as verificações semânticas do `sc`. O comando `sc action validate <arquivo>` usa o esquema embutido e valida a definição portátil sem ler o perfil ou conectar a um host. [JSON Schema Draft 2020-12](https://json-schema.org/draft/2020-12)

## Campos de primeiro nível

| Campo | Tipo | Presença e padrão | Regra |
| --- | --- | --- | --- |
| `schema_version` | Inteiro | Obrigatório | `1`. A action exige a versão explícita. |
| `id` | Texto | Obrigatório | `namespace.nome`, com dois segmentos de 1 a 32 caracteres. Cada segmento começa com letra ASCII minúscula e aceita letras minúsculas, dígitos e `_`. Deve ser único no diretório. |
| `description` | Texto não vazio | Obrigatório | Descreve a operação, a unidade medida quando aplicável e os efeitos esperados. |
| `target` | Texto | Obrigatório | Nome lógico de 1 a 64 caracteres. Começa com letra ASCII minúscula e aceita letras minúsculas, dígitos, `_` e `-`. Referencia o arquivo `mcp_roles/<target>.yaml` do perfil. |
| `command` | Lista | Obrigatório | Executável literal e seus argumentos. A v1 admite um comando por action. |
| `examples` | Lista de textos não vazios | Opcional, `[]` | Exemplos de pedidos em linguagem natural que ajudam a IA a escolher a action. |
| `parameters` | Mapa de parâmetros | Opcional, `{}` | Declara os argumentos que o usuário ou o MCP pode fornecer para esta execução. |
| `timeout` | Texto com segundos inteiros | Opcional, `30s` | De `1s` a `120s`. Inclui fila, conexão, handshake e execução. |
| `output` | Objeto | Opcional, `{format: text}` | Define o formato do resultado e uma comparação opcional para destacar linhas. |

Os nomes de parâmetros, valores locais e campos de saída começam com letra ASCII minúscula e aceitam letras minúsculas, dígitos e `_`, até 32 caracteres. A estrutura é fechada em todos os níveis. O validador Go rejeita chaves desconhecidas ou repetidas, tipos YAML incompatíveis, mais de um documento, âncoras e aliases. Erros identificam o arquivo e o campo ou a linha.

## Parâmetros de execução

Cada entrada em `parameters` tem os campos abaixo. O exemplo `cpu_limit` usa os limites inclusivos `1` e `100` e padrão `80`.

| Campo | Tipo | Presença e regra |
| --- | --- | --- |
| `description` | Texto não vazio | Obrigatório. Explica o significado e a unidade do valor. |
| `type` | Texto | Obrigatório. `integer` na v1. |
| `min` | Inteiro de 32 bits | Obrigatório. Limite inferior inclusivo. |
| `max` | Inteiro de 32 bits | Obrigatório. Limite superior inclusivo, maior ou igual a `min`. |
| `default` | Inteiro de 32 bits | Opcional. Deve ficar entre `min` e `max`. Quando omitido, o chamador precisa informar o valor. |

O `sc` valida `min ≤ max`, aplica o padrão quando o argumento não é fornecido e rejeita argumentos desconhecidos. Na CLI, a sintaxe é `--param cpu_limit=90`. No MCP, a ferramenta recebe `{"cpu_limit": 90}`. Um parâmetro pode alimentar um argumento do comando, uma comparação de saída ou ambos. O limiar OpenShift é usado apenas na análise da saída.

## Comando e referências

`command[0]` é o nome ou caminho literal do executável. Cada item seguinte descreve um argumento inteiro, em uma destas formas:

| Forma | Fonte e significado |
| --- | --- |
| `"top"` | Texto literal, passado como um argumento. |
| `{parameter: nome}` | Inteiro de `parameters.nome`, formatado como texto para o executável. |
| `{binding: nome}` | Texto não vazio de `values.nome` no arquivo `mcp_roles/<target>.yaml` do perfil local. |
| `{binding: nome, flag: "--context"}` | Referência com prefixo de opção, convertida em um argumento `--context=valor`. O mesmo `flag` opcional pode ser usado com `parameter`. |

Um objeto de referência aceita exatamente um entre `binding` e `parameter`. `flag` aceita uma opção longa, que começa com `--` e uma letra ASCII, seguida de letras, dígitos ou hífens. Um parâmetro posicional exige `min` não negativo. Para passar valores negativos, use `flag`. Um valor local posicional que começa com `-` e qualquer argumento com NUL são recusados. O adaptador SSH serializa argumentos individuais para o shell POSIX. A revisão considera os efeitos do executável e de suas opções no host remoto.

## Formato da saída

| Campo | Presença e regra |
| --- | --- |
| `output.format` | Obrigatório se `output` estiver presente. `text` devolve `stdout` por host e só aceita o próprio `format`. `table` devolve linhas estruturadas. |
| `output.fields` | Obrigatório em `table`. Mapa com pelo menos um campo. O nome `highlighted` é reservado. |
| `output.fields.<nome>.column` | Obrigatório. Título exato da coluna no cabeçalho, sem espaços e respeitando maiúsculas e minúsculas. |
| `output.fields.<nome>.type` | Obrigatório. `string` copia o conteúdo da célula. `percent` converte um inteiro não negativo com `%` para número. A leitura admite percentuais acima de `100`; os limites do parâmetro são definidos à parte. |
| `output.fields.<nome>.missing` | Opcional, `[]`. Lista de marcadores sem espaços que viram `null`, como `["<unknown>"]`. |
| `output.highlight` | Opcional em `table`. Com a regra presente, o `sc` inclui `highlighted` em cada linha. |
| `output.highlight.field` | Obrigatório se há `highlight`. Nome de um campo declarado com `type: percent`. |
| `output.highlight.operator` | Obrigatório se há `highlight`. A v1 aceita `greater_than` e compara estritamente `>`. |
| `output.highlight.parameter` | Obrigatório se há `highlight`. Nome de um parâmetro inteiro declarado. |

O parser usa a primeira linha não vazia como cabeçalho e separa colunas por espaços ou tabs. Cabeçalho incompatível ou ausência de linhas interpretáveis gera erro de interpretação. Linhas inválidas ou métricas ausentes deixam o resultado parcial quando há informação aproveitável. Uma linha cujo campo de comparação seja `null` fica sem destaque. O relatório do piloto OpenShift descreve os nós retornados pela coleta.

## Vínculos e aprovação locais

Cada arquivo em `mcp_roles/` tem o nome do alvo lógico e aceita `host`, um alias do inventário, **ou** `tags`, uma lista não vazia de tags que o host deve possuir. `jump_host` opcional aponta para um salto configurado. `values` opcional mapeia nomes para textos não vazios, como `kube_context`. Um vínculo ausente, uma seleção sem hosts ou uma referência inválida bloqueia a conexão. [Vínculo Linux](exemplos/mcp_roles/linux-fleet.yaml) · [Vínculo OpenShift](exemplos/mcp_roles/openshift-prod.yaml)

- `sc action enable <id>` mostra o plano e pede confirmação para a CLI. `sc action enable <id> --mcp` também aprova a publicação pelo MCP. A opção global `config.mcp.enabled` é independente dessas duas aprovações.
- A aprovação gerada pelo `sc` vincula a definição, o escopo CLI ou MCP e o plano exibido, incluindo o esquema de parâmetros, seus limites e padrões, o contexto, o usuário, os destinos e o salto. Os valores dos parâmetros são fornecidos e validados a cada chamada. Alterar a definição, o vínculo ou os membros de uma tag exige nova aprovação. A CLI guarda seu estado em `mcp_roles/.approvals.yaml`, separado dos vínculos editáveis.
- `sc action disable <id>` revoga a aprovação também quando a definição já foi removida. A revogação se aplica a novas chamadas. Uma chamada já admitida usa o plano aprovado no início e segue com seu contexto e prazo próprios.

## Exemplos e verificação offline

- [Linux mínimo](exemplos/linux.health.yaml) usa `uptime` com saída de texto, uma vez por host da seleção de tags.
- [OpenShift completo](exemplos/openshift.node_usage.yaml) usa `oc adm top nodes` no alias administrativo e recebe o contexto do vínculo local. O cabeçalho `CPU(%)` e o marcador `<unknown>` seguem o `oc` 4.20. O limiar é aplicado ao percentual exibido. [Formatação de métricas no `oc` 4.20](https://github.com/openshift/oc/blob/release-4.20/vendor/k8s.io/kubectl/pkg/metricsutil/metrics_printer.go)

```bash
sc action validate tasks/01-contrato-yaml/exemplos/linux.health.yaml
sc action validate tasks/01-contrato-yaml/exemplos/openshift.node_usage.yaml
```

A fixture abaixo pode ser salva como `top-nodes.txt` e avaliada com `sc action validate tasks/01-contrato-yaml/exemplos/openshift.node_usage.yaml --sample top-nodes.txt`.

```text
NAME       CPU(cores)  CPU(%)     MEMORY(bytes)  MEMORY(%)
worker-a   800m        80%        250Mi          10%
worker-b   810m        81%        250Mi          10%
worker-c   <unknown>   <unknown>  <unknown>      <unknown>
```

Com padrão `80`, `worker-b` é o único destaque. `worker-c` tem `cpu_percent: null` e deixa a coleta parcial. Com `--param cpu_limit=81`, nenhum nó fica em destaque. A validação estrutural passa com código `0`. A avaliação da amostra acima retorna resultado parcial e código `1`.

## Resultado e aceite

- CLI e MCP compartilham um envelope `action_id`, `status` e `results`, em ordem estável por alvo. `ok` representa coleta completa, `partial` indica dados úteis com lacuna e `error` indica rejeição ou falha sem dados úteis. A rejeição anterior à execução inclui `error` e `results: []`.
- Cada resultado inclui `target`, `status`, `duration_ms` e `exit_code` quando disponível. Os estados por alvo são `ok`, `partial`, `ssh_error`, `command_error`, `parse_error`, `timeout`, `cancelled` e `output_limit`. A saída é `stdout` em `text` ou `rows` em `table`. Resultados parciais incluem avisos. Alertas de CPU são dados da coleta.
- Validar os exemplos e casos negativos em CI. Cobrir versão `"1"`, campo desconhecido, chave duplicada, `min > max`, referência ausente, `fields` com `text`, referência com `binding` e `parameter`, vínculo com `host` e `tags`, cabeçalho incompatível e a regra de `80/81/null`.
- Comprovar que uma action pode usar dois perfis com vínculos distintos. Manter no piloto até 20 alvos por chamada, até 4 execuções SSH por processo e 64 KiB por fluxo e por host. Scripts, múltiplos passos e cruzamento com inventário de nós entram como evoluções do formato.
