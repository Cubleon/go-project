# Сервис заказов

REST API на Go 1.22 создаёт и читает заказы, меняет их статусы и возвращает историю. HTTP-шлюз `cmd/api` проверяет JWT и вызывает `cmd/orders` по gRPC. Сервис `cmd/orders` выполняет бизнес-операции и хранит данные в PostgreSQL 17.

```text
Клиент → REST / cmd/api → gRPC / cmd/orders → PostgreSQL
```

## Запуск через Docker Compose

Выполните из корня репозитория с установленным Docker Compose.

```bash
docker compose up
```

В другом терминале проверьте API.

```bash
curl -fsS http://127.0.0.1:8080/health
```

Compose дожидается PostgreSQL, выполняет миграции, затем запускает gRPC-сервис и HTTP API. Порт API опубликован на `127.0.0.1`. По умолчанию для локальной работы используются следующие учётные данные.

| Сервис | Пользователь | Пароль |
|---|---|---|
| API, администратор | `admin` | `admin-dev-password` |
| API, чтение | `reader` | `reader-dev-password` |
| PostgreSQL | `orders` | `orders-dev-password` |

Порт, пароли и ключ подписи JWT можно переопределить в `.env` на основе [`.env.example`](.env.example). Для уже созданного тома PostgreSQL укажите пароль пользователя `orders`, заданный при инициализации базы.

Откройте [Swagger UI](http://127.0.0.1:8080/swagger/index.html). Команды ниже показывают состояние, результат миграции и остановку сервисов с сохранением данных в томе PostgreSQL.

```bash
docker compose ps -a
docker compose logs migrate
docker compose stop
docker compose logs api orders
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

Для примера в терминале понадобится `jq`. Если вы изменили порт или учётные данные в `.env`, подставьте свои значения в команды.

```bash
BASE_URL="http://127.0.0.1:${HTTP_PORT:-8080}"
ADMIN_TOKEN=$(curl -fsS -X POST -u "${ADMIN_USERNAME:-admin}:${ADMIN_PASSWORD:-admin-dev-password}" \
  "$BASE_URL/api/v1/auth/token" | jq -er .access_token)
READER_TOKEN=$(curl -fsS -X POST -u "${READER_USERNAME:-reader}:${READER_PASSWORD:-reader-dev-password}" \
  "$BASE_URL/api/v1/auth/token" | jq -er .access_token)

ORDER_ID=$(curl -fsS -X POST "$BASE_URL/api/v1/orders" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":2,"price":500000}]}' | jq -er .id)
curl -fsS "$BASE_URL/api/v1/orders" -H "Authorization: Bearer $READER_TOKEN"
curl -fsS "$BASE_URL/api/v1/orders/$ORDER_ID" -H "Authorization: Bearer $READER_TOKEN"
curl -fsS -X PATCH "$BASE_URL/api/v1/orders/$ORDER_ID/status" \
  -H "Authorization: Bearer $ADMIN_TOKEN" -H 'Content-Type: application/json' \
  -d '{"status":"processing"}'
curl -fsS "$BASE_URL/api/v1/orders/$ORDER_ID/history" -H "Authorization: Bearer $READER_TOKEN"
```

Цена передаётся целым числом в копейках. Заказ начинается со статуса `new`. Допустимы переходы `new → processing`, `new → cancelled`, `processing → completed` и `processing → cancelled`. Ошибки имеют поля `error` и `code`. Неверные данные дают `400`, отсутствующий или недействительный токен — `401`, недостаточные права — `403`, отсутствующий заказ — `404`, недопустимый переход — `409`.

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

API-тесты проходят через настоящий gRPC-канал с хранилищем в памяти. Для интеграционных тестов укажите URL отдельной PostgreSQL, в которой пользователь может создавать схемы, и добавьте `migrate` в `PATH`.

```bash
export TEST_DATABASE_URL='postgres://orders@127.0.0.1:5432/orders_test?sslmode=disable'
make test-integration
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
