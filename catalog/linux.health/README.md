# Saúde dos hosts Linux

Autor: @alexeiev

Executa `uptime` uma vez por host e retorna o tempo de atividade e a carga média de 1, 5 e 15 minutos. O utilitário precisa estar disponível no `PATH` do usuário SSH. Basta permissão para executar a consulta. O comando de coleta apenas lê dados do sistema.

## Vínculo local

Exemplo para `mcp_roles/linux-fleet.yaml` no perfil escolhido. A seleção inclui os hosts cadastrados com **ambas** as tags.

```yaml
tags: [linux, lab]
```

## Validar offline

Execute a partir da raiz do repositório, com o binário `sc` no PATH.

```bash
sc ai action validate catalog/linux.health/action.yaml
sc ai action validate catalog/linux.health/action.yaml --sample catalog/linux.health/fixtures/stdout.txt
```

A amostra fictícia retorna `ok` e preserva o texto de `uptime`. O [resultado esperado](fixtures/expected.json) registra o envelope do interpretador. Confira as instruções de revisão e instalação no [README do catálogo](../README.md).
