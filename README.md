# Сервис заказов

HTTP-шлюз на Go 1.22 проверяет JWT и передаёт запросы сервису заказов по gRPC. Сервис хранит заказы, позиции и историю статусов в PostgreSQL 17.

```text
Клиент → REST API → gRPC-сервис заказов → PostgreSQL
```

## Запуск и миграции

Выполните из корня проекта. Compose запустит PostgreSQL, применит миграции и дождётся готовности обоих Go-сервисов.

```bash
docker compose up -d --wait
docker compose ps -a
docker compose logs migrate
```

При первом запуске на пустой базе в логах мигратора появится `1/u init`. Миграция создаёт таблицы `orders`, `order_items` и `order_status_history`. Заказ, его позиции и первая запись истории сохраняются в одной транзакции. [SQL-миграция](migrations/000001_init.up.sql)

Для локального запуска предусмотрены две учётные записи API.

| Роль | Логин | Пароль |
|---|---|---|
| Создание, чтение и смена статуса | `admin` | `admin-dev-password` |
| Чтение заказов и истории | `reader` | `reader-dev-password` |

Настройки локального запуска можно переопределить в `.env`. [Пример конфигурации](.env.example) · [Swagger UI](http://127.0.0.1:8080/swagger/index.html)

## Запросы к REST API через curl

Проверьте `/health` и получите JWT для обеих ролей. В ответе `/health` ожидается `200 OK`.

```bash
API=http://127.0.0.1:8080
curl -i "$API/health"
curl -i -X POST -u admin:admin-dev-password "$API/api/v1/auth/token"
curl -i -X POST -u reader:reader-dev-password "$API/api/v1/auth/token"
```

Скопируйте `access_token` из каждого ответа в соответствующую переменную. Токены действуют 15 минут.

```bash
ADMIN_TOKEN='вставьте токен admin'
READER_TOKEN='вставьте токен reader'
```

Создайте заказ. В ответе ожидаются `201 Created`, статус `new` и сумма `1000000` копеек.

```bash
curl -i -X POST "$API/api/v1/orders" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":2,"price":500000}]}'
```

Подставьте `id` из ответа вместо `1`. Запросите список заказов и отдельный заказ с токеном `reader`.

```bash
ORDER_ID=1
curl -i -H "Authorization: Bearer $READER_TOKEN" "$API/api/v1/orders"
curl -i -H "Authorization: Bearer $READER_TOKEN" "$API/api/v1/orders/$ORDER_ID"
```

Смените статус с токеном `admin`. В истории должны появиться `new` и `processing`.

```bash
curl -i -X PATCH "$API/api/v1/orders/$ORDER_ID/status" \
  -H "Authorization: Bearer $ADMIN_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"status":"processing"}'
curl -i -H "Authorization: Bearer $READER_TOKEN" "$API/api/v1/orders/$ORDER_ID/history"
```

Проверьте права доступа. Запрос списка без токена вернёт `401`, а попытка изменить статус с токеном `reader` вернёт `403`.

```bash
curl -i "$API/api/v1/orders"
curl -i -X PATCH "$API/api/v1/orders/$ORDER_ID/status" \
  -H "Authorization: Bearer $READER_TOKEN" \
  -H 'Content-Type: application/json' \
  -d '{"status":"completed"}'
```

## Тесты и проверки

Запустите тесты бизнес-логики и HTTP API. Затем проверьте проект на гонки данных, выполните статический анализ и сборку.

```bash
go test ./internal/service -cover
go test -v ./internal/handler
go test -race ./...
go vet ./...
go build ./...
```

Интеграционные тесты проверяют миграции и транзакции на отдельной PostgreSQL. Для них установите CLI `migrate` версии `4.20.1` и добавьте его в `PATH`. [Релиз golang-migrate](https://github.com/golang-migrate/migrate/releases/tag/v4.20.1)

```bash
docker run -d --rm --name orders-test-db -p 127.0.0.1:55432:5432 \
  -e POSTGRES_PASSWORD=orders-test-password postgres:17-alpine
docker exec orders-test-db pg_isready -h 127.0.0.1 -U postgres
```

Когда `pg_isready` покажет `accepting connections`, запустите тесты и остановите тестовую БД.

```bash
TEST_DATABASE_URL='postgres://postgres:orders-test-password@127.0.0.1:55432/postgres?sslmode=disable' make test-integration
docker stop orders-test-db
```

Если Go 1.22 на macOS выдаёт `missing LC_UUID`, задайте `CGO_ENABLED=1` и `GOFLAGS=-ldflags=-linkmode=external` для локального запуска тестов.

## Корректная остановка и перезапуск

`docker compose stop` отправляет сервисам `SIGTERM`. Шлюз и gRPC-сервис дают активным запросам до десяти секунд на завершение. При штатной остановке в логах появятся сообщения `HTTP server shut down` и `order gRPC server shut down`, а контейнеры получат статус `Exited (0)`.

```bash
docker compose stop
docker compose logs --tail=10 api orders
docker compose ps -a
```

После запуска ещё раз запросите историю того же заказа. Записи `new` и `processing` останутся в PostgreSQL.

```bash
docker compose up -d --wait
curl -i -H "Authorization: Bearer $READER_TOKEN" "$API/api/v1/orders/$ORDER_ID/history"
```
