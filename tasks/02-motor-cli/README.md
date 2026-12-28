# 02. Motor de execução e CLI

Responsável proposto `sc_go_ssh`. Depende da [configuração versionada](../00-configuracao-versionada/README.md) e do [contrato YAML](../01-contrato-yaml/README.md).

- [x] Validar a definição, resolver o plano local e executar o plano com contexto de cancelamento. O motor devolve dados e erros para apresentação pela CLI e para integração na etapa MCP.
- [x] Registrar `sc action list`, `run <id>`, `enable <id>` e `disable <id>`. `validate --sample <arquivo>` interpreta uma saída de exemplo sem SSH. `run --dry-run` mostra o plano efetivo sem conectar. `run --json` expõe o resultado compartilhado. `run` e `validate --sample` aceitam `--param nome=valor` repetido para parâmetros distintos. A CLI sai com `0` para resultado completo e `1` para resultado parcial, erro, configuração inválida ou chamada negada. O código remoto, quando disponível, fica no resultado por host.
- [x] Carregar o perfil selecionado e aplicar o fluxo de migração comum quando o comando precisar do inventário. `validate` e `validate --sample` são offline. Resolver o vínculo em `mcp_roles/<target>.yaml`, com seleção por alias ou interseção de tags, usuário efetivo e jump host. O motor recebe o plano pronto. As alterações de `mcp_roles/.approvals.yaml` são serializadas entre processos e publicadas atomicamente. [Resolução do plano](../../internal/actions/plan.go) · [Aprovações](../../internal/actions/approval.go)
- [x] Manter autenticação SSH por chaves privadas configuradas e verificar as chaves do destino e do salto em `known_hosts`. Rejeitar `--ignore-host-key` nos novos fluxos. Serializar cada argumento para o shell POSIX. O adaptador opera sem instalação automática de chave pública e sem cadastro de chaves de host. [Adaptador SSH das actions](../../cmd/action_ssh.go)
- [x] Aplicar limite de alvos, concorrência, prazos e captura separada de `stdout` e `stderr`. Em timeout ou cancelamento, fechar sessão e transportes SSH, inclusive o salto, e devolver os resultados disponíveis. O comportamento de processos remotos descendentes depende do destino. [Motor de execução](../../internal/actions/execute.go)

## Aceite

- As validações, a prévia e uma action sem habilitação válida fazem zero conexões. O SSH em loopback cobre destino direto e via bastion, argumentos com espaços ou aspas, comando com erro, timeout e falha parcial.
- Chaves desconhecidas ou divergentes para destino e salto são rejeitadas, inclusive quando a chamada tentaria ignorar a verificação de identidade.
- Um cancelamento durante handshake ou sessão fecha os recursos, preserva resultados prontos e impede iniciar hosts enfileirados.
- A execução deixa o inventário e `known_hosts` intactos e respeita os limites de captura. Mudanças deliberadas de habilitação ficam em `mcp_roles/.approvals.yaml`. Os testes dos fluxos atuais passam.
