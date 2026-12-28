# 09. Ciclo de vida e diagnóstico do MCP

- `sc mcp start --instance <nome>` inicia o servidor com stdio em primeiro plano. O cliente também pode continuar chamando `sc mcp`.
- `sc mcp status [--instance <nome>]` informa as sessões ativas do perfil, com PID, versão, caminho do executável e estado da negociação com o cliente.
- `sc mcp logs [--instance <nome>] [--pid <pid>]` mostra o log da última sessão que corresponde aos filtros, mesmo após falha ou encerramento.
- `sc mcp stop --pid <pid>` solicita o encerramento somente de uma sessão ativa registrada no perfil. O cliente abre a próxima conexão.
- Estado e logs MCP ficam em diretórios por sessão em `logs/mcp/` no perfil. Os logs incluem os IDs das actions, omitindo argumentos, saídas remotas e credenciais.
- Novos logs de túnel vão para `~/.sshControl/logs/tunnels/`. O estado e os logs históricos ficam no diretório anterior, inclusive para túneis já em execução.
- Valide dois clientes simultâneos, negociação MCP, troca do binário, parada seletiva, erro de inicialização e isolamento por perfil.

## Validação

- A suíte com detector de corridas, `go vet`, lint, a validação da skill e os builds para macOS/arm64 e Linux/amd64 passaram.
- A substituição atômica de um executável de teste deixou as duas sessões anteriores visíveis com o build inicial. Depois da parada seletiva, a nova conexão no mesmo caminho publicou o novo build e o outro cliente continuou respondendo.
- Um app-server do Codex com perfil temporário concluiu a negociação MCP e produziu logs com as causas das recusas, sem registrar os argumentos de teste.
- O teste do túnel em background confirmou o novo log e a continuidade da gravação de um descritor legado. Nenhum host de produção participou da validação.
