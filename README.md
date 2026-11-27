# Сервис заказов

Сервис предоставляет REST API для создания и просмотра заказов, изменения их статусов и получения истории изменений. Заказы хранятся в памяти приложения.

## Структура проекта

- `cmd/api/` — запуск HTTP-сервера.
- `internal/handler/` — маршруты API, обработка запросов и middleware.
- `internal/order/` — модели заказов, ошибки и интерфейс репозитория.
- `internal/repository/memory/` — хранение заказов в памяти.
- `internal/service/` — бизнес-логика заказов и модульные тесты.
- `docs/` — сгенерированная документация Swagger.

## Запуск

Требуются Go 1.22 или новее и Git.

Из корня проекта подготовьте зависимости и запустите сервер.

```bash
go mod tidy
go run ./cmd/api
```

По умолчанию сервер слушает порт `8080`. Адрес можно задать переменной `HTTP_ADDR`.

Проверьте доступность запущенного сервиса в другом терминале.

```bash
curl http://localhost:8080/health
```

Сервер должен вернуть `200 OK` с телом `{"status":"ok"}`.

## Работа с API

Для запросов к конкретному заказу подставьте `id` из ответа на создание. У первого заказа после запуска `id` равен `1`.

| Метод | Маршрут | Назначение | Команда для проверки |
| --- | --- | --- | --- |
| `GET` | `/health` | Проверяет доступность сервиса и возвращает `200 OK` | `curl -i http://localhost:8080/health` |
| `POST` | `/api/v1/orders` | Создаёт заказ в статусе `new` и возвращает `201 Created` | `curl -i http://localhost:8080/api/v1/orders -H 'Content-Type: application/json' -d '{"items":[{"name":"Keyboard","quantity":1,"price":500000}]}'` |
| `GET` | `/api/v1/orders` | Возвращает список заказов в порядке создания | `curl -i http://localhost:8080/api/v1/orders` |
| `GET` | `/api/v1/orders/{id}` | Возвращает заказ по ID | `curl -i http://localhost:8080/api/v1/orders/1` |
| `PATCH` | `/api/v1/orders/{id}/status` | Меняет статус заказа с `new` на `processing` в этом примере | `curl -i -X PATCH http://localhost:8080/api/v1/orders/1/status -H 'Content-Type: application/json' -d '{"status":"processing"}'` |
| `GET` | `/api/v1/orders/{id}/history` | Возвращает историю статусов в хронологическом порядке | `curl -i http://localhost:8080/api/v1/orders/1/history` |

## Swagger

После запуска сервиса документация API доступна в [Swagger UI](http://localhost:8080/swagger/index.html).

Для обновления документации Swagger используйте следующую команду.

```bash
swag init -g cmd/api/main.go -o docs
```

## Проверка

```bash
go test ./...
go test ./internal/service/... -cover
go vet ./...
go build ./...
```
