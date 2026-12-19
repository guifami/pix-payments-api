# PIX Payments API

API de contas, chaves e pagamentos PIX em Go. O pedido responde na hora, e o dinheiro muda de conta logo depois, com o Kafka no meio.

- **Nenhum centavo se perde.** Débito, crédito, situação do pagamento e evento são gravados na mesma transação, com as duas contas travadas.
- **Nenhum pagamento some.** Com o Kafka fora do ar, o evento espera no banco e sai quando ele volta.
- **Nada é cobrado duas vezes.** Repetir o pedido com a mesma `X-Idempotency-Key` devolve a primeira resposta, e uma mensagem repetida do Kafka não muda nada.

## Arquitetura

Hexagonal com DDD: o domínio e os casos de uso não conhecem HTTP, SQL nem Kafka.

```mermaid
flowchart LR
    Cliente([Cliente]) -->|REST| Http[httpadapter]
    Kafka[[Kafka]] -->|eventos| Consumidor[consumer]

    subgraph Aplicação
        Entrada[["ports/in"]] --> Casos[usecase] --> Dominio[domain]
        Casos --> Saida[["ports/out"]]
    end

    Http --> Entrada
    Consumidor --> Entrada
    Saida -.-> Repositorios[repositórios] --> Banco[(PostgreSQL)]
    Saida -.-> Outbox[outbox] --> Banco
    Banco --> Relay[relay] --> Kafka
```

### O caminho de um pagamento

```mermaid
sequenceDiagram
    actor C as Cliente
    participant A as API
    participant B as PostgreSQL
    participant K as Kafka
    C->>A: POST /pix/payments
    A->>B: pagamento PENDING + evento (uma transação)
    A-->>C: 202 Accepted
    B->>K: relay envia pix.payment.initiated
    K->>A: consumidor recebe
    A->>B: trava as contas, debita, credita, COMPLETED ou FAILED + evento
    A->>K: confirma a leitura
    B->>K: relay envia pix.payment.completed ou failed
```

Enviar direto ao Kafka deixaria uma brecha: se a aplicação caísse entre gravar no banco e enviar a mensagem, o pagamento ficaria parado para sempre. Por isso o evento é gravado na tabela `outbox_events` junto com o pagamento, e o `relay` o envia depois.

As contas são travadas sempre na mesma ordem, para que dois pagamentos opostos, de Ana para Maria e de Maria para Ana, não fiquem esperando um pelo outro.

### Banco

```mermaid
erDiagram
    accounts ||--o{ pix_keys : "tem até 5"
    accounts ||--o{ pix_transactions : paga
    accounts |o--o{ pix_transactions : recebe
    accounts {
        uuid id PK
        varchar cpf UK
        bigint balance_cents "nunca negativo"
        varchar status
    }
    pix_keys {
        uuid id PK
        uuid account_id FK
        varchar key_type "CPF, CNPJ, PHONE, EMAIL, EVP"
        varchar key_value UK
    }
    pix_transactions {
        uuid id PK
        uuid payer_account_id FK
        uuid receiver_account_id FK
        varchar receiver_key
        bigint amount_cents "maior que zero"
        varchar status "PENDING, COMPLETED, FAILED"
        varchar failure_reason
    }
    outbox_events {
        bigint id PK
        varchar topic
        jsonb payload
    }
```

| Pasta | Conteúdo |
|---|---|
| `internal/domain` | Conta, dinheiro em centavos, CPF, chave PIX e os estados do pagamento |
| `internal/application` | Casos de uso e os contratos de entrada e saída |
| `internal/adapters/in` | REST com Gin e consumidor do Kafka |
| `internal/adapters/out` | Repositórios, outbox e o relay que envia ao Kafka |
| `internal/infrastructure` | Configuração, conexão com o banco e com o Kafka |
| `migrations` | Criação das tabelas |

## Tecnologias

| Tecnologia | Uso |
|---|---|
| Go 1.26 | Linguagem |
| Gin | Rotas HTTP |
| PostgreSQL 16 | Contas, chaves, pagamentos e eventos |
| Apache Kafka | Processamento dos pagamentos |
| golang-migrate | Versões do banco |
| Swagger | Documentação da API |
| Zap | Logs em JSON, sem CPF nem chaves |
| Testcontainers | Testes com PostgreSQL de verdade |
| Docker Compose | Ambiente completo |
| GitHub Actions | Testes a cada envio |

## Rodar

Precisa apenas do Docker.

```bash
docker compose up --build
```

| Endereço | O que é |
|---|---|
| http://localhost:8000/swagger/index.html | Documentação para testar no navegador |
| http://localhost:8000/health | Situação da API e do banco |
| http://localhost:8080 | Tópicos e mensagens do Kafka |

Para mudar portas, senha do banco ou chaves de acesso, copie `.env.example` para `.env`.

Para programar com a API fora do Docker, com Go 1.26:

```bash
make infra
make run
```

## Um pagamento pelo terminal

```bash
API=http://localhost:8000/api/v1
novo() { curl -s "$API/accounts" -d "{\"owner_name\":\"$1\",\"cpf\":\"$2\"}" | sed 's/.*"id":"\([^"]*\)".*/\1/'; }
ANA=$(novo Ana 11144477735)
MARIA=$(novo Maria 52998224725)

curl "$API/accounts/$ANA/deposit" -d '{"amount_cents":50000}'
curl "$API/pix/keys" -d "{\"account_id\":\"$MARIA\",\"key_type\":\"EMAIL\",\"key_value\":\"maria@example.com\"}"
curl "$API/pix/payments" -H 'X-Idempotency-Key: almoco-1' \
  -d "{\"payer_account_id\":\"$ANA\",\"receiver_key\":\"maria@example.com\",\"amount_cents\":15000}"
curl "$API/accounts/$MARIA/balance"
```

Os CPFs acima são números de teste. A pasta `postman` tem a mesma sequência, com os cenários de erro.

## Endpoints

| Método | Caminho | O que faz |
|---|---|---|
| `POST` | `/api/v1/accounts` | Cria uma conta |
| `GET` | `/api/v1/accounts/{id}` | Mostra a conta |
| `GET` | `/api/v1/accounts/{id}/balance` | Mostra o saldo |
| `POST` | `/api/v1/accounts/{id}/deposit` | Deposita |
| `GET` | `/api/v1/accounts/{id}/pix/keys` | Lista as chaves |
| `GET` | `/api/v1/accounts/{id}/pix/payments` | Lista os pagamentos feitos |
| `POST` | `/api/v1/pix/keys` | Registra uma chave |
| `GET` | `/api/v1/pix/keys/{chave}` | Mostra a chave |
| `DELETE` | `/api/v1/pix/keys/{chave}?account_id=` | Apaga a chave, só para o dono |
| `POST` | `/api/v1/pix/payments` | Inicia um pagamento |
| `GET` | `/api/v1/pix/payments/{id}` | Mostra a situação do pagamento |

## Testes

```bash
make test
```

Os testes do banco sobem um PostgreSQL no Docker. Alguns deles:

- 40 pagamentos ao mesmo tempo com saldo para 10: exatamente 10 passam e a soma dos saldos não muda.
- 60 pagamentos opostos ao mesmo tempo, sem travar.
- O banco falha em cada passo do processamento: nada muda, e a nova tentativa conclui.
- A mesma mensagem processada 10 vezes ao mesmo tempo move o dinheiro uma vez.

## Limites conhecidos

As respostas guardadas para `X-Idempotency-Key` e a contagem do limite por IP ficam na memória. Com mais de uma instância da API, as duas precisariam de um armazenamento comum, como o Redis.
