# 05. Actions de referência e catálogo

Responsáveis propostos `sc_skill_catalog` e coordenação. Depende do [contrato YAML](../01-contrato-yaml/README.md) e do validador offline da [CLI](../02-motor-cli/README.md).

- [x] Preparar no repositório uma entrada de exemplo por action em `catalog/<id>/`, com `action.yaml`, `README.md` e fixtures falsas de saída e resultado esperado. Começar com `linux.health` e `openshift.node_usage`. Para usar uma entrada, copiar `action.yaml` para `mcp/<id>.yaml` e configurar o vínculo local em `mcp_roles/<target>.yaml`. A cópia preserva o estado desabilitado de uma action nova.
- [x] Em cada README, documentar o utilitário remoto, as permissões necessárias, a saída esperada, o binding local de exemplo e o procedimento de validação. Usar aliases fictícios e a mesma definição YAML nos dois perfis do teste de portabilidade.
- [x] Documentar o fluxo de contribuição em que a skill prepara os arquivos, o usuário revisa o conteúdo e envia um PR para dev. Os mantenedores revisam o comando e suas permissões. A suíte Go usada na CI verifica esquema, IDs únicos e fixtures offline.

## Aceite

- Outra pessoa consegue copiar os dois YAMLs, configurar seus vínculos locais e validar as fixtures sem alterar as actions.
- As fixtures podem rodar no CI sem rede ou credenciais. A revisão do YAML permite identificar os comandos, parâmetros e requisitos do ambiente antes da habilitação.
- A publicação do repositório comunitário e a distribuição pela CLI formam uma etapa posterior, depois do teste de portabilidade.

## Verificação

- As entradas estão no [catálogo do repositório](../../catalog/README.md). O pacote `catalog` na suíte Go valida as definições e o resultado das amostras, além de conferir a cópia OpenShift que acompanha a skill.
- Os mesmos dois YAMLs foram copiados para dois perfis fictícios. A prévia da CLI resolveu aliases, usuário, tags, saltos e contexto de cada perfil. As duas actions ficaram pendentes de aprovação em ambos.
- A validação offline preservou a saída Linux e registrou o resultado OpenShift parcial, com somente o nó de 81% em destaque e uma métrica indisponível. Testes isolados confirmaram a rejeição de esquema inválido, ID repetido, fixture divergente, amostra sem dados úteis e parâmetro duplicado.
