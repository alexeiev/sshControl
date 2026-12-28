# 10. Seleção de hosts por chamada de leitura

- Actions com `effect: read` aceitam um filtro opcional de aliases na CLI e no MCP. Omitir o filtro executa em todos os alvos do plano.
- O filtro é uma lista não vazia de aliases exatos e distintos. Qualquer alias ausente no plano resolvido após exclusões invalida a chamada antes do SSH. O filtro preserva a ordem dos alvos do plano.
- A CLI oferece `--host <alias>` repetível em `sc action run`, inclusive no dry-run. O MCP publica `hosts` como lista de textos. Se a action já declara o parâmetro inteiro `hosts`, o filtro chama-se `_sc_hosts`; o inteiro mantém o nome e as regras existentes.
- A aprovação continua cobrindo o plano completo. A CLI real e o MCP conferem a aprovação desse plano antes de executar qualquer subconjunto. A seleção de uma chamada não altera a role, a definição ou o fingerprint.
- Valide lista inteira, subconjunto, aliases inexistentes e excluídos, entrada malformada, actions sem efeito declarado ou com efeito de escrita, aprovações desatualizadas e compatibilidade do parâmetro inteiro `hosts`.

## Validação

- Em um perfil temporário do Codex, a chamada com um alias retornou só esse alvo. Sem filtro, retornou todos os alvos. Um alias excluído na lista bloqueou a chamada inteira.
- Alterar a role bloqueou uma seleção que ainda constava no plano até o plano completo ser reaprovado. Depois da aprovação, a mesma conexão MCP aceitou um alias recém-incluído.
- O dry-run da CLI exibiu somente o alias pedido. A validação usou destinos locais de teste.
- No teste de integração SSH em loopback, a execução filtrada abriu conexão com o alvo escolhido e o segundo listener ficou sem conexões.
