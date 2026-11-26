# Сервис заказов

REST API для создания заказов, получения заказа и списка заказов, изменения статусов и просмотра истории. Заказ создаётся в статусе `new` и может перейти в `processing` или `cancelled`. Из `processing` можно перейти в `completed` или `cancelled`. Сумма рассчитывается по ценам и количеству позиций. Цены хранятся в минимальных денежных единицах.

HTTP-обработчики на `chi` принимают и возвращают JSON. Слой `service` проверяет данные и переходы статусов, а потокобезопасный репозиторий хранит заказы в памяти до перезапуска. Журнал запросов пишется в JSON через `log/slog`.

## Запуск

Требуется Go 1.24 или новее. По умолчанию сервер слушает порт `8080`. Адрес задаётся переменной `HTTP_ADDR`.

```bash
go run ./cmd/api
```

## Работа с API

После запуска доступен [Swagger UI](http://localhost:8080/swagger/index.html). Для повторной генерации спецификации используйте `make swagger`.

Первый заказ после запуска получает ID `1`.

```bash
base_url=http://localhost:8080
curl -fsS "$base_url/health"
curl -fsS "$base_url/api/v1/orders" \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":1,"price":500000}]}'
curl -fsS "$base_url/api/v1/orders"
curl -fsS "$base_url/api/v1/orders/1"
curl -fsS -X PATCH "$base_url/api/v1/orders/1/status" \
  -H 'Content-Type: application/json' \
  -d '{"status":"processing"}'
curl -fsS "$base_url/api/v1/orders/1/history"
```

## Проверка

```bash
go test ./...
go test ./internal/service/... -cover
go test -race ./...
go vet ./...
go build ./...
```
