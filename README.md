![GIRUS](girus-logo.png)

**Escolha seu idioma / Elija su idioma:** [Português](README.md) | [Español](README.es.md)

# GIRUS: Plataforma de Laboratórios Interativos

Versão 0.5.0 Codename: "Maracatu" - Maio de 2025

## Visão Geral

GIRUS é uma plataforma open-source de laboratórios interativos que permite a criação, gerenciamento e execução de ambientes de aprendizado prático para tecnologias como Linux, Docker, Kubernetes, Terraform e outras ferramentas essenciais para profissionais de DevOps, SRE, Dev e Platform Engineering.

Desenvolvida pela LINUXtips, a plataforma GIRUS se diferencia por ser executada localmente na máquina do usuário, eliminando a necessidade de infraestrutura na nuvem ou configurações complexas. Através de um CLI intuitivo, os usuários podem criar rapidamente ambientes de prática na própria máquina, separados do resto do sistema por um cluster local.

## Principais Diferenciais

- **Execução Local**: Diferentemente de outras plataformas como Katacoda ou Instruqt que funcionam como SaaS, o GIRUS é executado diretamente na máquina do usuário através de containers Docker e Kubernetes, e o melhor, é que o projeto é open source e gratuito.
- **Ambientes Isolados**: Cada laboratório é executado em um ambiente isolado no Kubernetes, garantindo segurança e evitando conflitos com o sistema host
- **Interface Intuitiva**: Terminal interativo com tarefas guiadas e validação automática de progresso
- **Fácil Instalação**: CLI simples que gerencia todo o ciclo de vida da plataforma (criação, execução e exclusão)
- **Atualização Simplificada**: Comando `update` integrado que verifica, baixa e instala novas versões automaticamente
- **Laboratórios Personalizáveis**: Sistema de templates baseado em ConfigMaps do Kubernetes que facilita a criação de novos laboratórios
- **Open Source**: Projeto totalmente aberto para contribuições da comunidade
- **Multilíngue**: o terminal do GIRUS fala português, espanhol, inglês, francês e chinês simplificado. Troque com `girus language <idioma>` (`pt`, `es`, `en`, `fr` ou `zh`), ou use a flag `--lang` ou a variável `GIRUS_LANG` em uma execução só. Cada laboratório traz os cinco idiomas no próprio arquivo.

## Gerenciamento de Repositórios e Laboratórios

O GIRUS implementa um sistema robusto de gerenciamento de repositórios e laboratórios, similar ao Helm para Kubernetes. Este sistema permite:

### Instalação
```bash
curl -fsSL https://girus.linuxtips.io | bash
```

Você precisa ter o Docker instalado em seu computador para poder instalar o Girus.

### Atualização da CLI

- **Verificar e Atualizar para a Última Versão**:
  ```bash
  girus update
  ```
  Este comando verifica se há uma versão mais recente do GIRUS CLI disponível, baixa e instala a atualização, oferecendo a opção de recriar o cluster após a atualização para garantir compatibilidade.

### Plantão no terminal

- **`girus`**: abre o painel com o estado do ambiente e os atalhos. Em scripts e pipes, continua mostrando a ajuda.
- **`girus plantao`**: coloca você de plantão em uma loja que roda de verdade no cluster. Algo quebra sem aviso, o pager toca e você assume, investiga, conserta e escreve o post mortem. Quem diz se a loja voltou é a medição.
- **`girus terminal`**: abre o terminal do laboratório em outra janela, ao lado do plantão.
- **`girus doctor`**: confere Docker, kind, kubectl, cluster, backend, token do cluster, interface e lab de plantão, e diz como resolver o primeiro problema.

O plantão exige um cluster criado com a versão 1.0. Para usar um backend em outro endereço, defina `GIRUS_BACKEND_URL`.

### Conta de aluno

Quem é aluno da LINUXtips pode ligar o Girus à conta na MESA:

- **`girus mesa login`**: mostra um código para confirmar no navegador, já na sua conta. A senha nunca passa pelo terminal.
- **`girus mesa whoami`**: mostra a conta ligada.
- **`girus mesa sync`**: envia os laboratórios concluídos para o seu perfil. O painel do `girus` já faz isso ao abrir.
- **`girus mesa privacy`**: mostra o que este Girus guarda e compartilha. Com `--apagar`, apaga os comandos guardados nesta máquina; com `--comandos off`, este computador nunca envia comandos.
- **`girus mesa logout`**: revoga o acesso e apaga a conta desta máquina.

Os nomes antigos, sem o `mesa` (`girus login`, `girus logout`, `girus whoami`, `girus sync` e `girus privacy`), continuam funcionando e avisam do nome novo.

Depois do login, e depois de você confirmar no terminal que a conta ligada é a sua, vão para a MESA o nome e o título do laboratório concluído, a tecnologia, quando terminou, a duração e quantas tarefas e dicas.

Como foi cada tarefa (nome da tarefa, tempo, dicas e onde você parou) e os comandos digitados só vão se você marcar isso na página de confirmação do login, em caixas que começam desmarcadas, e só vale para o que acontecer depois. Você muda de ideia quando quiser, na sua conta.

Os comandos passam por um mascaramento de senhas, tokens e dados pessoais antes de serem guardados e de novo antes de saírem. Ele é uma rede de proteção, não uma garantia: uma senha digitada solta, sem nada em volta que a identifique, passa. Um comando digitado com um espaço na frente não é registrado. Os detalhes estão em [docs/login-mesa.md](docs/login-mesa.md).

### Projetos dos treinamentos

Os projetos dos treinamentos têm checks por capítulo. O Girus roda os mesmos checks na sua máquina, com o código que está no seu disco, sem login e sem precisar de commit:

- **`girus mesa install -f pacote.yaml`**: confere e instala o pacote de um projeto. Instalar de novo atualiza.
- **`girus mesa projects`**: lista os projetos e capítulos instalados.
- **`girus mesa verify`**: rodado na pasta do capítulo, manda o código para um pod do seu cluster e mostra cada check conforme ele termina. A pasta precisa ter o nome do capítulo (`fase-3-cap-01`); fora dela, diga qual é: `girus mesa verify fase-3-cap-01 --path pasta`. Com `--verbose`, mostra o log inteiro. Ctrl+C cancela.
- **`girus mesa history`**: mostra os ensaios anteriores.

Para experimentar sem ser estudante da LINUXtips, o primeiro capítulo de Docker está aberto em [linuxtips/giropops-status-docker](https://github.com/linuxtips/giropops-status-docker). Você recebe uma aplicação pronta, escreve o `Dockerfile` e confere com o Girus 1.0.1 ou mais novo:

```bash
git clone https://github.com/linuxtips/giropops-status-docker.git
cd giropops-status-docker
girus mesa install -f giropops-status.yaml
cd fase-3-cap-01
girus mesa verify
```

Na primeira vez o `verify` reprova, porque o `Dockerfile` é a sua parte. O passo a passo está no [roteiro do capítulo](https://github.com/linuxtips/giropops-status-docker/blob/main/fase-3-cap-01/ROTEIRO.md).

O resultado é um ensaio: **quem aprova o capítulo é a MESA**, e nada do projeto é enviado para lá. O `verify` sai com código 1 quando o capítulo não passa.

Vai para o pod o que está na pasta do capítulo e nos caminhos extras que o pacote pede, até 50 MiB, menos o que o `.gitignore` exclui, a pasta `.git` e os links que apontam para fora. Uma cópia de cada resultado fica em `~/.girus/projetos`, em arquivos que só você lê.

Os scripts de um pacote rodam no seu cluster, alguns em container privilegiado. Instale só pacotes de fontes em que você confia.

### Laboratórios de terceiros

Um laboratório roda comandos no seu cluster com privilégios de administrador, em um container privilegiado. Instale só de fontes em que você confia. O GIRUS só aceita repositórios por HTTPS, instala apenas o ConfigMap do laboratório, confere o sha256 quando o índice traz um e avisa quando a origem não é o repositório oficial.

O Girus funciona por inteiro sem login.

### Token do cluster

O Girus só abre para quem tem o cluster. Ao criar o cluster, o `girus create cluster` sorteia um token e o guarda em um Secret (`girus-api-token`, no namespace `girus`). Quem alcança o Secret é quem tem o kubeconfig do cluster, e a API passa a responder só a quem prova que tem o token.

O token nunca trafega. Os comandos do `girus` assinam cada chamada com ele, uma por uma, e o navegador entra com um código de uso único:

- **`girus open`**: abre o Girus no navegador, já autenticado. Com o nome de um laboratório (`girus open linux-comandos-basicos`), abre direto nele. O painel do `girus` e o fim do `girus create cluster` abrem do mesmo jeito.
- **`girus open --codigo`**: mostra um código para colar na tela "Abra o Girus pelo terminal". É o caminho para abrir de outra máquina ou em um navegador que não é o padrão. O código vale por 5 minutos e uma vez só; até ser usado, não o mostre em tela compartilhada.

Abrir `http://localhost:8000` na mão mostra essa tela, com o campo para o código. A sessão do navegador vale 7 dias, ou até o cluster ser recriado, e fica guardada só para o endereço do Girus. Para encerrá-la antes, use "Sair deste navegador", no fim da lista de laboratórios.

O que o token não cobre:

- Outro usuário da mesma máquina que consiga ocupar as portas 8000 ou 8080 no lugar do Girus, por exemplo quando o Girus não está no ar. Contra isso o token não protege.
- Um laboratório de terceiros malicioso. Ele já roda com privilégios de administrador dentro do cluster, e o token mora lá. Instale só de fontes em que você confia.

Para trocar o token, recrie o cluster. Um cluster criado antes dessa proteção continua funcionando sem ela, e o `girus doctor` avisa; para ligar, recrie com `girus delete cluster` e `girus create cluster`.

### Acesso pela rede

Por padrão, o GIRUS só aceita conexões da própria máquina (`localhost`), porque a API dá acesso a pods privilegiados. Para expor em outro endereço, por exemplo em uma VM de uma rede confiável, defina o IP e libere a origem no backend:

```bash
GIRUS_BIND_ADDRESS=192.168.0.10 girus create cluster
kubectl set env -n girus deployment/girus-backend GIRUS_ALLOWED_ORIGINS=http://192.168.0.10:8000
```

Na outra máquina, abra `http://192.168.0.10:8000` e cole o código mostrado por `girus open --codigo`, rodado onde o cluster está. O acesso é por HTTP, sem criptografia: o código, a sessão e tudo o que você digitar passam abertos pela rede, por isso só exponha o Girus em uma rede em que você confia.

Pelo IP, isso basta. Se o acesso for por um nome, como `http://devbox:8000`, use esse nome na origem liberada. O backend só responde a `localhost`, a endereços IP e aos nomes das origens liberadas; outros nomes entram em `GIRUS_ALLOWED_HOSTS`, separados por vírgula. É o que impede um site qualquer de alcançar a API usando um nome que aponte para a sua máquina.

### Repositórios

- **Adicionar Repositórios**: 
  ```bash
  girus repo add linuxtips https://raw.githubusercontent.com/badtuxx/girus-labs/main
  ```

- **Listar Repositórios**:
  ```bash
  girus repo list
  ```

- **Remover Repositórios**:
  ```bash
  girus repo remove linuxtips
  ```

- **Atualizar Repositórios**:
  ```bash
  girus repo update linuxtips https://raw.githubusercontent.com/badtuxx/girus-labs/main
  ```

### Suporte a Repositórios Locais (file://)

O GIRUS agora suporta repositórios locais usando o prefixo `file://`. Isso é útil para testar laboratórios ou desenvolver repositórios sem precisar publicar em um servidor remoto.

#### Exemplo de uso:

```bash
# Adicionando um repositório local
./girus repo add meu-local file:///caminho/absoluto/para/seu-repo

```

> **Nota:** O caminho após `file://` deve ser absoluto e apontar para o diretório onde está o `index.yaml` do repositório.

Você pode listar, buscar e instalar laboratórios normalmente a partir de repositórios locais, assim como faria com repositórios remotos.

### Laboratórios

- **Listar Laboratórios Disponíveis**:
  ```bash
  girus lab list
  ```

- **Instalar Laboratório**:
  ```bash
  girus lab install linuxtips linux-basics
  ```

- **Buscar Laboratórios**:
  ```bash
  girus lab search docker
  ```

### Estrutura de Repositórios

Os repositórios seguem uma estrutura padronizada:

```
repositorio/
├── index.yaml           # Índice do repositório
└── labs/               # Diretório contendo os laboratórios
    ├── lab1/
    │   ├── lab.yaml    # Definição do laboratório
    │   └── assets/     # Recursos do laboratório (opcional)
    └── lab2/
        ├── lab.yaml
        └── assets/
```

### Formato dos Arquivos

#### index.yaml
```yaml
apiVersion: v1
generated: "2024-03-20T10:00:00Z"
entries:
  lab-name:
    - name: lab-name
      version: "1.0.0"
      description: "Descrição do laboratório"
      keywords:
        - keyword1
        - keyword2
      maintainers:
        - "Nome <email@exemplo.com>"
      url: "https://github.com/seu-repo/raw/main/labs/lab-name/lab.yaml"
      created: "2024-03-20T10:00:00Z"
      digest: "sha256:hash-do-arquivo"
```

#### lab.yaml
```yaml
apiVersion: girus.linuxtips.io/v1
kind: Lab
metadata:
  name: lab-name
  version: "1.0.0"
  description: "Descrição do laboratório"
  author: "Nome do Autor"
  created: "2024-03-20T10:00:00Z"
spec:
  environment:
    image: ubuntu:22.04
    resources:
      cpu: "1"
      memory: "1Gi"
    volumes:
      - name: workspace
        mountPath: /workspace
        size: "1Gi"

  tasks:
    - name: "Nome da Tarefa"
      description: "Descrição da tarefa"
      steps:
        - description: "Descrição do passo"
          command: "comando"
          expectedOutput: "saída esperada"
          hint: "Dica para o usuário"

  validation:
    - name: "Nome da Validação"
      description: "Descrição da validação"
      checks:
        - command: "comando"
          expectedOutput: "saída esperada"
          errorMessage: "Mensagem de erro"
```

## Arquitetura

O projeto GIRUS é composto por quatro componentes principais:

1. **GIRUS CLI**: Ferramenta de linha de comando que gerencia todo o ciclo de vida da plataforma
2. **Backend**: API Golang que orquestra os laboratórios através da API do Kubernetes
3. **Frontend**: Interface web React que fornece acesso ao terminal interativo e às tarefas
4. **Templates de Laboratórios**: Definições YAML para os diferentes laboratórios disponíveis

### Diagrama de Fluxo de Arquitetura

```
┌─────────────┐     ┌──────────────┐     ┌──────────────┐
│  GIRUS CLI  │────▶│ Kind Cluster │────▶│ Kubernetes   │
└─────────────┘     └──────────────┘     └──────────────┘
                                               │
                                               ▼
┌─────────────┐     ┌──────────────┐     ┌──────────────┐
│  Terminal   │◀───▶│   Frontend   │◀───▶│   Backend    │
│ Interativo  │     │    (React)   │     │     (Go)     │
└─────────────┘     └──────────────┘     └──────────────┘
                                               │
                                               ▼
                                         ┌──────────────┐
                                         │  Templates   │
                                         │     Labs     │
                                         └──────────────┘
```

## Componentes Detalhados

### GIRUS CLI

GIRUS (GIRUS Is Really Useful System) é uma ferramenta CLI desenvolvida pela LINUXtips para criar e gerenciar ambientes de laboratório práticos.

## Instalação

### Usando o script de instalação

```bash
curl -fsSL https://girus.linuxtips.io | bash
```

### Usando o Makefile

Clone o repositório e execute `make <comando>`.

Aqui estão os comandos disponíveis:

### Compilação e Instalação

* **`make build`** (ou simplesmente `make`): Compila o binário `girus` para o seu sistema operacional atual e o coloca no diretório `dist/`. Este é o comando padrão se você executar `make` sem argumentos.
* **`make install`**: Compila o binário (se ainda não estiver compilado) e o move para `/usr/local/bin/girus`, tornando-o acessível globalmente no seu sistema. Requer permissões de superusuário (`sudo`).
* **`make clean`**: Remove o diretório `dist/` e todos os arquivos de build gerados.
* **`make release`**: Compila o binário `girus` para múltiplas plataformas (Linux, macOS, Windows - amd64 e arm64) e os coloca no diretório `dist/`.

### Versionamento

O GIRUS CLI utiliza um sistema de versionamento dinâmico baseado em git tags. O processo de build detecta automaticamente a versão com base nos seguintes critérios:

* Se existir uma tag git (ex: `v0.3.0`), essa versão será utilizada removendo o prefixo `v` (resultado: `0.3.0`)
* Se não existirem tags, será utilizada a versão padrão `0.3.0`
* Para builds locais, você pode compilar com uma versão específica através do seguinte comando:

```bash
go build -o girus -ldflags="-X 'github.com/badtuxx/girus-cli/internal/common.Version=0.5.0'" ./main.go
```

Para verificar a versão atual do binário, execute:

```bash
./girus version
```

Os workflows CI/CD do projeto também utilizam este mecanismo de versionamento dinâmico para as builds do Docker e artefatos de release, garantindo consistência em todo o processo de build.

### Gerenciamento de Dependências (Go Modules)

* **`make check-updates`**: Verifica se há atualizações disponíveis para as dependências Go do projeto.
* **`make upgrade-all`**: Atualiza todas as dependências Go para suas versões mais recentes e executa `go mod tidy`.
* **`make upgrade MODULE=<nome/do/modulo>`**: Atualiza uma dependência Go específica para a versão mais recente. Substitua `<nome/do/modulo>` pelo caminho do módulo (ex: `make upgrade MODULE=github.com/spf13/cobra`).
* **`make tidy`**: Executa `go mod tidy` para remover dependências não utilizadas e limpar os arquivos `go.mod` e `go.sum`.
* **`make deps`**: Exibe o gráfico de dependências do projeto.

### Primeiros Passos
## Criando seu Primeiro Cluster
Após instalar o GIRUS, o primeiro passo é criar um cluster Kubernetes local usando Kind:

  ```bash
  girus create cluster
  ```
## Este comando irá:

- **Verificar se o Docker está rodando**
- **Instalar o Kind (se não estiver presente)**
- **Criar um cluster Kubernetes local**
- **Instalar os componentes do GIRUS (backend, frontend, etc.)**
- **Configurar os serviços necessários**

> **Nota:** O processo pode levar alguns minutos na primeira execução, pois precisa baixar as imagens Docker necessárias.

- **Verificando o Status do Cluster**:
Para verificar se o cluster foi criado com sucesso:
  ```bash
  # Verificar clusters Kind disponíveis
  kind get clusters

  # Verificar pods do GIRUS
  kubectl get pods -n girus

  # Verificar serviços do GIRUS
  kubectl get services -n girus
  ```

**Gerenciando o Cluster**:
Para verificar o status:
  ```bash
  # Listar clusters disponíveis
  kind get clusters

  # Verificar se o cluster está saudável
  kubectl cluster-info
  ```

 **Deletar o Cluster**:

  ```bash
  # Remover o cluster quando não precisar mais
  kind delete cluster --name girus
  ```
**Recriar o Cluster**:

  ```bash
  # Se precisar recriar o cluster
  kind delete cluster --name girus
  girus create cluster
  ```

## Repositório de Labs

Este repositório contém uma coleção de labs práticos para diferentes tecnologias, organizados nas seguintes categorias:

### AWS Labs
- AWS LocalStack com Terraform
- AWS S3 Storage
- AWS DynamoDB NoSQL
- AWS Lambda Serverless

### Terraform Labs
- Fundamentos do Terraform
- Terraform com AWS
- Provisioners e Módulos no Terraform

### Kubernetes Labs
- Fundamentos do Kubernetes
- Deployment no Kubernetes
- Exploração de Recursos
- Serviços e Redes
- ConfigMaps e Secrets
- CronJobs

### Docker Labs
- Fundamentos do Docker
- Gerenciamento de Containers
- Fundamentos de Redes
- Volumes
- Docker Compose

### Linux Labs
- Comandos Básicos
- Gerenciamento de Usuários
- Permissões de Arquivos
- Processamento de Texto
- Gerenciamento de Processos
- Shell Script
- Monitoramento de Sistema

## Usando os Labs

### Adicionar o Repositório

```bash
# Adicionar o repositório oficial
girus repo add girus-cli https://raw.githubusercontent.com/badtuxx/girus-cli/main/index.yaml

# Ou adicionar localmente para desenvolvimento
girus repo add girus-cli file:///caminho/para/girus-cli
```

### Listar Labs Disponíveis

```bash
girus lab list
```

### Iniciar um Lab

```bash
girus lab start <nome-do-lab>
```

Por exemplo:
```bash
girus lab start aws_localstack_terraform
```

## Contribuindo com Labs

Para contribuir com novos labs, siga estas etapas:

1. Crie um novo diretório em `labs/<nome-do-lab>`
2. Adicione um arquivo `lab.yaml` com a estrutura do lab
3. Atualize o `index.yaml` com as informações do novo lab
4. Envie um Pull Request

### Estrutura do Lab

```yaml
name: nome-do-lab
title: "Título do Lab"
description: "Descrição detalhada do lab"
duration: 45m
image: "ubuntu:20.04"
tasks:
  - name: "Nome da Tarefa"
    description: "Descrição da tarefa"
    steps:
      - "Passo 1: Faça isso"
      - "Passo 2: Execute aquilo"
    validation:
      - command: "comando para verificar"
        expectedOutput: "saída esperada"
        errorMessage: "Mensagem de erro personalizada"
```
## Integração com Sistemas de Aprendizado

O GIRUS foi criado pela LINUXtips para melhorar a experiência de aprendizado dos alunos, mas não é restrito aos alunos da LINUXtips, você pode usar o GIRUS em qualquer lugar que você precise de um ambiente prático para aprender ou testar novas tecnologias, por exemplo:

1. **Complemento para Cursos Online**:
   - Ambiente prático para reforçar conteúdo teórico
   - Validação automatizada de exercícios
   - Experiência hands-on sem necessidade de infraestrutura adicional

2. **Treinamentos Corporativos**:
   - Ambientes padronizados para todos os participantes
   - Fácil distribuição de exercícios práticos
   - Redução de custos com infraestrutura

3. **Preparação para Certificações**:
   - Simulação de ambientes similares aos exames
   - Tarefas baseadas em syllabus oficial
   - Feedback imediato sobre o progresso

## Contribuição e Comunidade

O GIRUS é um projeto open-source que depende da contribuição da comunidade para crescer. Existem várias formas de contribuir:

### Desenvolvimento
- Correção de bugs e melhorias no código-fonte
- Implementação de novos recursos
- Otimização de performance
- Testes e garantia de qualidade

### Criação de Conteúdo
- Desenvolvimento de novos templates de laboratórios
- Tradução do conteúdo para outros idiomas
- Elaboração de tutoriais e documentação

### Divulgação
- Compartilhamento do projeto nas redes sociais
- Apresentações em eventos e conferências
- Artigos sobre o uso e benefícios da plataforma

### Processo de Contribuição
1. Fork o repositório em [GitHub](https://github.com/badtuxx/girus)
2. Crie uma branch para sua feature (`git checkout -b feature/nova-funcionalidade`)
3. Faça suas alterações e commit (`git commit -m 'Adiciona nova funcionalidade'`)
4. Push para a branch (`git push origin feature/nova-funcionalidade`)
5. Abra um Pull Request

## Roadmap de Desenvolvimento

O projeto GIRUS tem um plano de desenvolvimento contínuo com os seguintes objetivos:

### Curto Prazo (3-6 meses)
- Expansão da biblioteca de laboratórios com o Girus Hub
- Melhorias na interface do usuário
- Suporte a múltiplos idiomas
- Integração com sistemas de badges/conquistas

### Médio Prazo (6-12 meses)
- Implementação de recursos colaborativos
- Sistema de competições e desafios
- Métricas avançadas de progresso
- Suporte a plugins de extensão

## Suporte e Contato

* **GitHub Issues**: [github.com/badtuxx/girus-cli/issues](https://github.com/badtuxx/girus-cli/issues)
* **GitHub Discussions**: [github.com/badtuxx/girus-cli/discussions](https://github.com/badtuxx/girus-cli/discussions)
* **Discord da Comunidade**: [discord.gg/linuxtips](https://discord.gg/linuxtips)

## Licença

Este projeto é distribuído sob a licença GPL-3.0. Veja o arquivo [LICENSE](LICENSE) para mais detalhes.

## Agradecimentos

O GIRUS é possível graças à contribuição de muitas pessoas e projetos:

- **Equipe LINUXtips**: Pelo desenvolvimento e manutenção do projeto
- **Contribuidores**: Desenvolvedores, criadores de conteúdo e tradutores
- **Projetos Open Source**: Go, React, Kubernetes, Kind, Docker e muitos outros
- **Comunidade**: Todos os usuários e apoiadores que acreditam no projeto

---

## FAQ - Perguntas Frequentes

**Q: O GIRUS funciona offline?**  
A: Sim, após a instalação inicial e download das imagens, o GIRUS pode funcionar completamente offline.

**Q: Quanto consome de recursos da minha máquina?**  
A: O GIRUS é otimizado para ser leve. Um cluster básico consome aproximadamente 1-2GB de RAM e requer cerca de 5GB de espaço em disco.

**Q: Posso criar laboratórios personalizados para minha equipe/empresa?**  
A: Absolutamente! O sistema de templates é flexível e permite a criação de laboratórios específicos para suas necessidades.

**Q: Como faço para atualizar o GIRUS para a versão mais recente?**  
A: Execute o comando `girus update`. O comando verificará se há uma versão mais recente disponível e, se houver, executará a atualização automaticamente. Após a atualização, você terá a opção de recriar o cluster para garantir a compatibilidade com as novas funcionalidades.

**Q: O GIRUS funciona em ambientes corporativos com restrições de rede?**  
A: Sim, após o download inicial das imagens, o GIRUS opera localmente sem necessidade de conexão externa.

**Q: Posso contribuir com novos laboratórios para o projeto?**  
A: Definitivamente! Contribuições são bem-vindas e valorizadas. Consulte a seção ["Contribuição e Comunidade"](#contribui%C3%A7%C3%A3o-e-comunidade) para detalhes.
