# Uso de CPU dos nós do OpenShift

Autor: @alexeiev

A action atende ao pedido «Valida o uso nos nós do OpenShift de produção». Executa `oc --context=… adm top nodes` no host administrativo e consulta as métricas do cluster. Usa o percentual inteiro de CPU exibido pelo `oc` e destaca os nós com uso estritamente acima de `cpu_limit`, cujo padrão é 80.

O usuário SSH precisa ter acesso ao `oc` e à configuração do contexto no host administrativo. O cluster precisa ter métricas disponíveis e a identidade do contexto precisa ter acesso de leitura às estatísticas dos nós. O procedimento oficial do OpenShift 4.20 lista a permissão `cluster-reader` e as métricas instaladas como pré-requisitos. Confira se a versão do `oc` produz as colunas `NAME` e `CPU(%)` usadas pela action. [Documentação de nós do OpenShift 4.20](https://docs.redhat.com/en/documentation/openshift_container_platform/4.20/html/nodes/working-with-nodes)

## Vínculo local

Exemplo para `mcp_roles/openshift-prod.yaml` no perfil escolhido. Use em `host` o alias da máquina que executa `oc`. O campo `jump_host` é necessário quando a conexão usa um salto separado. O contexto referencia a configuração existente no host administrativo.

```yaml
host: ocp-admin-exemplo
jump_host: bastion-exemplo
values:
  kube_context: ocp-exemplo
```

## Validar offline

Execute a partir da raiz do repositório, com o binário `sc` no PATH.

```bash
sc ai action validate catalog/openshift.node_usage/action.yaml
sc ai action validate catalog/openshift.node_usage/action.yaml --sample catalog/openshift.node_usage/fixtures/stdout.txt
sc ai action validate catalog/openshift.node_usage/action.yaml --sample catalog/openshift.node_usage/fixtures/stdout.txt --param cpu_limit=81
```

Com o limiar padrão, a amostra fictícia destaca `worker-b` com 81%. `worker-a` fica sem destaque com 80% e a métrica de `worker-c` fica indisponível. Com o limiar de 81%, os três nós ficam sem destaque. A validação da amostra retorna código `1` com status `partial` nos dois casos. O [resultado esperado](fixtures/expected.json) registra o envelope com o limiar padrão. A action relata os nós retornados pelo `oc`. Confira as instruções de revisão e instalação no [README do catálogo](../README.md).
