# Сервис заказов

REST API на Go 1.22 создаёт и читает заказы, меняет их статусы и возвращает историю. HTTP-шлюз `cmd/api` проверяет JWT и вызывает `cmd/orders` по gRPC. Сервис `cmd/orders` выполняет бизнес-операции и хранит данные в PostgreSQL 17.

```text
Клиент → REST / cmd/api → gRPC / cmd/orders → PostgreSQL
```

## Запуск через Docker Compose

Для демонстрации понадобятся Docker Compose, `curl` и `jq`. Выполняйте команды из корня репозитория в одном терминале, чтобы сохранить переменные с адресом API, токенами и ID заказа.

```bash
docker compose up -d --wait
docker compose ps -a
BASE_URL="http://$(docker compose port api 8080)"
curl -isS "$BASE_URL/health"
```

`GET /health` вернёт `200 OK` и `{"status":"ok"}`. Команда `docker compose up` запускает тот же набор контейнеров с выводом логов в терминал.

Compose дожидается PostgreSQL, выполняет миграции, затем запускает gRPC-сервис и HTTP API. Порт API опубликован на `127.0.0.1`. По умолчанию для локальной работы используются следующие учётные данные.

| Сервис | Пользователь | Пароль |
|---|---|---|
| API, администратор | `admin` | `admin-dev-password` |
| API, чтение | `reader` | `reader-dev-password` |
| PostgreSQL | `orders` | `orders-dev-password` |

Порт, пароли и ключ подписи JWT можно переопределить в `.env` на основе [`.env.example`](.env.example). Для уже созданного тома PostgreSQL укажите пароль пользователя `orders`, заданный при инициализации базы.

### Миграции, gRPC и Swagger

Покажите версию схемы и повторный запуск миграций. Для текущей схемы `version` равен `1`, а `dirty` равен `f`. Повторный запуск выводит `no change`.

```bash
docker compose logs migrate
docker compose exec -T db psql -X -U orders -d orders \
  -c 'SELECT version, dirty FROM schema_migrations;'
docker compose run --rm --no-deps migrate
```

Проверьте gRPC-сервис отдельным вызовом стандартного gRPC health check. Затем откройте [Swagger UI](http://127.0.0.1:8080/swagger/index.html) или выведите все семь HTTP-операций из спецификации.

```bash
docker compose exec -T orders /usr/local/bin/order-backend -healthcheck=127.0.0.1:50051
curl -fsS "$BASE_URL/swagger/doc.json" | jq -r '
  .paths | to_entries[] | .key as $path |
  .value | keys[] | "\(ascii_upcase) \($path)"
'
```

## Доступ и маршруты

Получите токен через `POST /api/v1/auth/token` с HTTP Basic. JWT подписан HS256 и действует 15 минут. Роль `reader` читает заказы и историю, `admin` также создаёт заказы и меняет их статусы. В Swagger UI укажите учётные данные в `BasicAuth`, вызовите маршрут выдачи токена, затем вставьте `Bearer <токен>` в `BearerAuth`.

| Метод | Маршрут | Доступ | Успешный код |
|---|---|---|---|
| GET | `/health` | Публичный | 200 |
| POST | `/api/v1/auth/token` | HTTP Basic | 200 |
| POST | `/api/v1/orders` | `admin` | 201 |
| GET | `/api/v1/orders` | `admin`, `reader` | 200 |
| GET | `/api/v1/orders/{id}` | `admin`, `reader` | 200 |
| PATCH | `/api/v1/orders/{id}/status` | `admin` | 200 |
| GET | `/api/v1/orders/{id}/history` | `admin`, `reader` | 200 |

### Выдача токенов

Блок получает токены обеих ролей и показывает тип токена и время жизни. Если задали другие учётные данные при запуске, подставьте их в команды. Для обновления истёкших токенов повторите этот блок.

```bash
TOKEN_URL="$BASE_URL/api/v1/auth/token"
ADMIN_AUTH=$(curl -fsS -D /dev/stderr -X POST \
  -u "${ADMIN_USERNAME:-admin}:${ADMIN_PASSWORD:-admin-dev-password}" "$TOKEN_URL")
READER_AUTH=$(curl -fsS -X POST \
  -u "${READER_USERNAME:-reader}:${READER_PASSWORD:-reader-dev-password}" "$TOKEN_URL")
ADMIN_TOKEN=$(printf '%s\n' "$ADMIN_AUTH" | jq -er .access_token)
READER_TOKEN=$(printf '%s\n' "$READER_AUTH" | jq -er .access_token)
printf '%s\n' "$ADMIN_AUTH" | jq '{token_type, expires_in}'
```

### Создание, чтение и смена статусов

Администратор создаёт заказ, а `reader` читает список, заказ по ID и историю. Проверьте `201 Created`, заголовок `Location`, сумму `1000000` копеек и последовательность `new → processing → completed`. Функция `create_order` также используется в демонстрации остановки.

```bash
ORDERS_URL="$BASE_URL/api/v1/orders"
create_order() {
  curl -fsS -D /dev/stderr -X POST "$ORDERS_URL" \
    -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
    -d '{"items":[{"name":"Keyboard","quantity":2,"price":500000}]}'
}

CREATED_ORDER=$(create_order)
printf '%s\n' "$CREATED_ORDER" | jq .
ORDER_ID=$(printf '%s\n' "$CREATED_ORDER" | jq -er .id)
ORDER_URL="$ORDERS_URL/$ORDER_ID"

curl -isS "$ORDERS_URL" -H "Authorization: Bearer $READER_TOKEN"
curl -isS "$ORDER_URL" -H "Authorization: Bearer $READER_TOKEN"
curl -isS -X PATCH "$ORDER_URL/status" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"processing"}'
curl -isS -X PATCH "$ORDER_URL/status" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"completed"}'
curl -isS "$ORDER_URL/history" -H "Authorization: Bearer $READER_TOKEN"
```

Цена передаётся целым числом в копейках. Допустимы переходы `new → processing`, `new → cancelled`, `processing → completed` и `processing → cancelled`.

### Ошибочные сценарии

Каждый вызов показывает HTTP-статус и тело с полями `error` и `code`.

```bash
# 400 INVALID_ORDER — пустой список позиций
curl -isS -X POST "$ORDERS_URL" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"items":[]}'

# 401 INVALID_CREDENTIALS — запрос токена без HTTP Basic
curl -isS -X POST "$TOKEN_URL"

# 401 UNAUTHORIZED — чтение без JWT
curl -isS "$ORDERS_URL"

# 403 FORBIDDEN — изменение статуса с ролью reader
curl -isS -X PATCH "$ORDER_URL/status" \
  -H "Authorization: Bearer $READER_TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"cancelled"}'

# 404 ORDER_NOT_FOUND — заказ с отсутствующим ID
curl -isS "$ORDERS_URL/9223372036854775807" -H "Authorization: Bearer $READER_TOKEN"

# 409 INVALID_STATUS_TRANSITION — попытка отменить завершённый заказ
curl -isS -X PATCH "$ORDER_URL/status" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"cancelled"}'
```

Отдельно можно показать `500 INTERNAL_ERROR`, временно остановив gRPC-сервис. Шлюз продолжит отвечать `200` на `/health`.

```bash
docker compose stop orders
curl -isS "$ORDERS_URL" -H "Authorization: Bearer $READER_TOKEN"
curl -isS "$BASE_URL/health"
docker compose up -d --wait orders
```

### Данные в PostgreSQL

Покажите заказ, его позиции и историю напрямую в БД. `ORDER_ID` берётся из ответа `POST /api/v1/orders`.

```bash
docker compose exec -T db psql -X -U orders -d orders \
  -v ON_ERROR_STOP=1 -v order_id="$ORDER_ID" <<'SQL'
SELECT id, total_price, status FROM orders WHERE id = :'order_id';
SELECT position, name, quantity, price FROM order_items
WHERE order_id = :'order_id' ORDER BY position;
SELECT status, changed_at FROM order_status_history
WHERE order_id = :'order_id' ORDER BY id;
SQL
```

## Graceful shutdown и перезапуск

Запустите блок целиком после получения токенов и объявления `create_order`. Он создаёт новый заказ, на четыре секунды блокирует его строку в PostgreSQL и запускает `PATCH` в фоне. Когда запрос ждёт блокировку, Compose отправляет HTTP-шлюзу `SIGTERM`. После снятия блокировки запрос должен вернуть `200 OK` со статусом `processing`, а процесс шлюза завершится с кодом `0`.

```bash
(
  set -eu
  demo_id=$(create_order | jq -er .id)

  sql() {
    docker compose exec -T db psql -X -qAt -v ON_ERROR_STOP=1 -U orders -d orders "$@"
  }

  wait_for_db() {
    for attempt in {1..20}; do
      if [ "$(sql -c "$1")" = t ]; then
        return 0
      fi
      sleep 0.1
    done
    printf '%s\n' 'Не дождались нужного состояния PostgreSQL.' >&2
    return 1
  }

  sql -v order_id="$demo_id" >/dev/null <<'SQL' &
SET application_name = 'defense-graceful';
BEGIN;
SELECT id FROM orders WHERE id = :'order_id' FOR UPDATE;
SELECT pg_sleep(4);
COMMIT;
SQL
  lock_pid=$!
  wait_for_db "SELECT EXISTS (SELECT FROM pg_stat_activity
    WHERE application_name = 'defense-graceful' AND wait_event = 'PgSleep')"

  curl -fsS -D /dev/stderr -X PATCH "$ORDERS_URL/$demo_id/status" \
    -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
    -d '{"status":"processing"}' &
  request_pid=$!
  wait_for_db "SELECT EXISTS (SELECT FROM pg_stat_activity
    WHERE wait_event_type = 'Lock' AND query LIKE 'SELECT id FROM orders WHERE id = % FOR UPDATE')"

  docker compose kill --signal SIGTERM api
  wait "$request_pid"
  wait "$lock_pid"
  docker compose wait api
  docker compose stop orders
  docker compose logs --tail=20 api orders
)
```

В логах шлюза после ответа `200` появится `HTTP server shut down`. Сервис заказов запишет `order gRPC server shut down`. Шлюз и gRPC-сервис ждут активные запросы до десяти секунд.

Проверьте сохранность исходного заказа и истории после остановки всего стека. `jq` вернёт `true` для последовательности `new`, `processing`, `completed`.

```bash
docker compose stop
docker compose up -d --wait
BASE_URL="http://$(docker compose port api 8080)"
ORDERS_URL="$BASE_URL/api/v1/orders"
ORDER_URL="$ORDERS_URL/$ORDER_ID"
curl -fsS "$ORDER_URL" -H "Authorization: Bearer $READER_TOKEN" | jq .
curl -fsS "$ORDER_URL/history" -H "Authorization: Bearer $READER_TOKEN" |
  jq -e '[.[].status] == ["new", "processing", "completed"]'
```

После демонстрации `docker compose down` удалит контейнеры, сохранив том PostgreSQL.

## PostgreSQL и запуск без Compose

Миграции хранятся в `migrations/` парами `up/down`. Первая создаёт `orders`, `order_items` и `order_status_history` с ключами, ограничениями и индексом истории. Создание заказа с позициями и записью `new` выполняется в одной транзакции. При смене статуса PostgreSQL блокирует строку заказа, затем сервис проверяет переход по актуальному состоянию. Новый статус и запись истории фиксируются вместе.

Для локального запуска установите Go 1.22, PostgreSQL 17 и CLI `migrate` версии `4.20.1` с драйвером PostgreSQL. Для Go 1.22 используйте готовый бинарник CLI. [Релиз golang-migrate](https://github.com/golang-migrate/migrate/releases/tag/v4.20.1)

В первом терминале укажите адрес своей БД и запустите сервис заказов.

```bash
export DATABASE_URL='postgres://orders@127.0.0.1:5432/orders?sslmode=disable'
# При необходимости задайте PGPASSWORD или используйте .pgpass.
make migrate-up
make run-orders
```

Повторный `make migrate-up` пропускает применённые миграции. `make migrate-down` откатывает одну версию. Откат первой миграции удаляет таблицы с заказами, поэтому проверяйте его на отдельной БД.

Во втором терминале загрузите конфигурацию JWT из `.env.example` или своего `.env` и запустите шлюз.

```bash
set -a
. ./.env.example
if [ -f .env ]; then . ./.env; fi
set +a
make run
```

`GRPC_ADDR` задаёт адрес прослушивания `cmd/orders`, `ORDERS_GRPC_TARGET` — адрес подключения шлюза. По умолчанию оба используют `127.0.0.1:50051`. `HTTP_ADDR` задаёт адрес и порт HTTP-сервера, по умолчанию `:8080`. При `SIGINT` или `SIGTERM` процессы прекращают принимать новые запросы и дают активным до десяти секунд на завершение. Сервис заказов затем закрывает пул PostgreSQL.

## Проверки и генерация

```bash
go test ./...
go test -race ./...
go test ./internal/service -cover
go vet ./...
go build ./...
```

API-тесты проходят через настоящий gRPC-канал с хранилищем в памяти. Блок ниже поднимает отдельную PostgreSQL на случайном локальном порту, проверяет `up → down → up` и запускает интеграционные тесты. Готовый бинарник `migrate` версии `4.20.1` должен быть в `PATH`. [Релиз golang-migrate](https://github.com/golang-migrate/migrate/releases/tag/v4.20.1)

```bash
(
  set -eu
  test_db=$(docker run -d --rm -p 127.0.0.1::5432 \
    -e POSTGRES_USER=orders -e POSTGRES_PASSWORD=orders-dev-password \
    -e POSTGRES_DB=orders_test postgres:17-alpine)
  trap 'docker stop "$test_db" >/dev/null' EXIT

  for attempt in {1..20}; do
    if docker exec "$test_db" pg_isready -q -h 127.0.0.1 -U orders -d orders_test; then
      break
    fi
    sleep 1
  done
  docker exec "$test_db" pg_isready -h 127.0.0.1 -U orders -d orders_test

  test_addr=$(docker port "$test_db" 5432/tcp)
  export DATABASE_URL="postgres://orders:orders-dev-password@$test_addr/orders_test?sslmode=disable"
  make migrate-up
  make migrate-down
  make migrate-up
  TEST_DATABASE_URL="$DATABASE_URL" make test-integration
)
```

Интеграционные тесты проверяют `up/down`, сохранение заказа с позициями и историей, откат при ошибке и блокировки при конкурирующих сменах статуса. Если системный загрузчик macOS выдаёт `missing LC_UUID` для бинарника Go 1.22, для локальных команд используйте `CGO_ENABLED=1` и `GOFLAGS=-ldflags=-linkmode=external` с установленными инструментами Xcode.

Сгенерированные файлы входят в репозиторий. Для обновления контракта установите `protoc` 29.3 и Go-плагины, для Swagger — `swag`. Бинарники генераторов должны быть в `PATH`.

```bash
go install google.golang.org/protobuf/cmd/protoc-gen-go@v1.36.4
go install google.golang.org/grpc/cmd/protoc-gen-go-grpc@v1.5.1
go install github.com/swaggo/swag/cmd/swag@v1.16.6
make proto
make swagger
```
