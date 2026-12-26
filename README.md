# Сервис заказов

HTTP REST API на Go для создания заказов, чтения заказов и управления их статусами. Данные хранятся в PostgreSQL. Это итоговый проект курса, он развивает сервис из КР №1. Условие контрольной лежит в [assignment.md](assignment.md).

После КР №1 добавлены:

- хранение заказов в PostgreSQL, миграции up/down и транзакции;
- контекст с таймаутом до SQL-запроса и корректная остановка по SIGINT/SIGTERM;
- API-тесты и интеграционные тесты;
- Dockerfile и Docker Compose;
- отдельные gRPC-сервисы каталога и корзины, proto-контракты, HTTP-шлюз и JWT.

Маршруты, тела ответов и коды из условия КР №1 сохранены. Поведение уточнено только для граничных случаев. Неизвестный маршрут и неподдерживаемый метод теперь тоже отвечают JSON. Тело больше 1 МиБ, переполнение суммы и нулевой байт в названии дают 400.

## Требования

| Инструмент | Версия | Для чего |
| --- | --- | --- |
| Go | 1.26 или новее | сборка, запуск, тесты |
| Docker с Compose | v2 | PostgreSQL и запуск всех сервисов |
| PostgreSQL | 17 | хранилище, запускается через Compose |

Вместо контейнера подойдёт любой PostgreSQL 17. Укажите его адрес в `DATABASE_URL` и `TEST_DATABASE_URL`.

Основные зависимости: `chi` для маршрутов, `pgx/v5` для PostgreSQL, `golang-migrate` для миграций, `swaggo` для Swagger, `grpc-go` и `protobuf` для gRPC, `golang-jwt/v5` для токенов, `testify` для тестов. Точные версии указаны в [go.mod](go.mod).

## Быстрый старт

Команды рассчитаны на bash или zsh.

```bash
cp .env.example .env
set -a; source .env; set +a

docker compose up -d --wait postgres
go run ./cmd/migrate up
go run ./cmd/api
```

Swagger UI: <http://localhost:8080/swagger/index.html>

Пример запроса:

```bash
curl -i -X POST http://localhost:8080/api/v1/orders \
  -H 'Content-Type: application/json' \
  -d '{"items":[{"name":"Keyboard","quantity":2,"price":150000}]}'
```

```json
{
  "id": 1,
  "items": [{ "name": "Keyboard", "quantity": 2, "price": 150000 }],
  "total_price": 300000,
  "status": "new",
  "created_at": "2026-12-26T10:00:00.123456Z"
}
```

Весь сценарий от создания до истории, включая ответы 400, 404 и 409, выполняет скрипт:

```bash
scripts/demo.sh orders
```

Остановите сервис одним Ctrl+C. После повторного запуска заказ и история доступны по тому же ID.

## Демо в Postman

Откройте **Order Service · Демо** в Postman. Если коллекции ещё нет, выберите **Import** и откройте [файл коллекции](postman/Order%20Service.postman_collection.json). Оставьте **No Environment**. Адреса сервисов и тестовые данные находятся во вкладке **Variables** коллекции.

Запускайте запросы по порядку кнопкой **Send** или выберите **Run** для всей папки.

| Папка | Что запустить | Что показать |
| --- | --- | --- |
| 01 · Жизненный цикл заказа | Достаточно [быстрого старта](#быстрый-старт) | Создайте заказ, переведите его в обработку и завершите. После попытки отмены с ответом 409 откройте историю ещё раз. В ней останутся три записи. |
| 02 · Покупка через корзину | [Полный Docker Compose](#docker-compose) | Сравните корзину без токена и после входа. Оформите покупку и откройте тот же заказ через API на порту 8080. |

Для эксперимента измените `quantity` или `price` в **Body** запроса создания заказа. Цены в JSON указаны в копейках. В ответе откройте **Visualization**, чтобы показать расчёт в рублях. В **Test Results** видны проверки, включая ожидаемые ошибки 400, 401, 404 и 409. Если сервис недоступен, раскройте стрелку у запроса с сохранённым примером, например у **02 · Создать заказ**.

При повторном запуске создаются новые заказы, а при регистрации ещё и новый покупатель. Postman подставляет ID и JWT автоматически. Чтобы показать сохранность данных после перезапуска сервиса, повторите чтение заказа и истории без повторного создания.

В режиме **Local Items** Postman сохраняет правки в рабочей копии в `postman/collections/`. Исходный JSON при этом не меняется. Чтобы перенести правки в репозиторий, экспортируйте коллекцию в формате v2.1 без токена и временных значений.

## Переменные окружения

Приложение не читает `.env` само, файл загружает команда `source`. Обязательные переменные не имеют значения по умолчанию, без них сервис не запускается. Свой `JWT_SECRET` можно создать командой `openssl rand -hex 32`.

| Переменная | По умолчанию | Кто использует | Назначение |
| --- | --- | --- | --- |
| `DATABASE_URL` | обязательная | все сервисы, `migrate` | адрес базы сервиса |
| `HTTP_ADDR` | `:8080`, у шлюза `:8081` | `api`, `gateway` | адрес HTTP-сервера |
| `GRPC_ADDR` | `:9090`, `:9091`, `:9092` | `api`, `catalog`, `cart` | адрес gRPC-сервера |
| `DB_MAX_CONNS` | `10` | все сервисы | размер пула соединений |
| `DB_CONNECT_TIMEOUT` | `5s` | все сервисы | предельное время проверки базы при старте |
| `DB_MAX_CONN_LIFETIME` | `30m` | все сервисы | через сколько соединение пересоздаётся |
| `DB_MAX_CONN_IDLE_TIME` | `5m` | все сервисы | через сколько закрывается простаивающее соединение |
| `REQUEST_TIMEOUT` | `5s` | `api`, `gateway` | предельное время HTTP-запроса |
| `SHUTDOWN_TIMEOUT` | `10s` | все сервисы | предельное время остановки |
| `JWT_SECRET` | обязательная | `gateway` | ключ подписи токенов, минимум 32 символа |
| `JWT_TTL` | `1h` | `gateway` | срок действия токена |
| `CATALOG_GRPC_ADDR` | `localhost:9091` | `cart`, `gateway` | адрес каталога |
| `CART_GRPC_ADDR` | `localhost:9092` | `gateway` | адрес корзины |
| `ORDER_GRPC_ADDR` | `localhost:9090` | `cart` | адрес gRPC сервиса заказов |
| `POSTGRES_PASSWORD` | обязательная | Compose | пароль PostgreSQL в контейнере |
| `POSTGRES_PORT` | `5432` | Compose | порт PostgreSQL на вашем компьютере |
| `TEST_DATABASE_URL` | не задана | тесты | сервер для интеграционных тестов |

Пароль входит в адрес базы, поэтому используйте в нём только буквы и цифры. Если вы меняете `POSTGRES_PASSWORD` или `POSTGRES_PORT`, исправьте их также в `DATABASE_URL` и `TEST_DATABASE_URL`. Пароль применяется только при создании тома PostgreSQL.

## Миграции

Файлы лежат в [migrations](migrations) и встроены в программу `migrate`. База выбирается через `DATABASE_URL`, набор миграций через `-service`. По умолчанию это `orders`.

```bash
go run ./cmd/migrate up        # применить все новые миграции
go run ./cmd/migrate down      # откатить последнюю миграцию
go run ./cmd/migrate version   # показать текущую версию
```

Для базы другого сервиса укажите и адрес, и флаг. Флаг ставится перед командой:

```bash
DATABASE_URL="postgres://app:$POSTGRES_PASSWORD@localhost:$POSTGRES_PORT/catalog?sslmode=disable" \
  go run ./cmd/migrate -service catalog up
```

## Тесты

```bash
go test ./...
go test -race ./...
go vet ./...
go build ./...
```

Интеграционные тесты требуют `TEST_DATABASE_URL`. **Без этой переменной они пропускаются, а** `go test` **всё равно печатает** `ok`**.** Пропуски видно в выводе `go test -v ./...`. Каждый тест создаёт на сервере временную базу `test_...`, применяет к ней миграции и удаляет её. Демонстрационные данные тесты не трогают.

| Уровень | Где лежит | Что проверяет |
| --- | --- | --- |
| Модульные | [internal/service](internal/service/order_service_test.go), [internal/cart](internal/cart/service_test.go), [internal/auth](internal/auth/auth_test.go) | валидация, сумма, переходы статусов, оформление корзины, токены |
| API | [internal/handler](internal/handler/router_test.go), [internal/gateway](internal/gateway/router_test.go) | маршруты, HTTP-коды, точный JSON |
| Интеграционные | [internal/repository/postgres](internal/repository/postgres/order_repository_integration_test.go), [migrations](migrations/migrations_integration_test.go), `internal/cart`, `internal/catalog`, `internal/auth` | миграции up/down/up, SQL, откат транзакций, параллельные изменения, отмена по контексту |

Запуск отдельных уровней:

```bash
go test ./internal/service/... -cover
go test ./internal/handler/...
go test -v ./internal/repository/postgres/... ./migrations/...
```

## HTTP API сервиса заказов

| Метод | Путь | Назначение | Код |
| --- | --- | --- | --- |
| GET | `/health` | проверка доступности | 200 |
| POST | `/api/v1/orders` | создание заказа | 201 |
| GET | `/api/v1/orders` | список заказов | 200 |
| GET | `/api/v1/orders/{id}` | заказ по ID | 200 |
| PATCH | `/api/v1/orders/{id}/status` | смена статуса | 200 |
| GET | `/api/v1/orders/{id}/history` | история статусов | 200 |

Ошибка всегда имеет один формат:

```json
{ "error": "status transition is not allowed", "code": "INVALID_STATUS_TRANSITION" }
```

| Код | Когда возвращается |
| --- | --- |
| 400 | некорректный JSON, ID, статус или данные заказа |
| 404 | заказ или маршрут не найден |
| 405 | метод не поддерживается |
| 409 | переход статуса запрещён |
| 500 | внутренняя ошибка, подробности есть только в логе |
| 504 | запрос не уложился в `REQUEST_TIMEOUT` |

Правила заказа:

- В заказе есть хотя бы одна позиция. У каждой позиции непустое название, `quantity > 0` и `price > 0`. Цена указана в минимальных денежных единицах.
- Новый заказ получает статус `new`.
- Разрешены переходы `new → processing`, `new → cancelled`, `processing → completed`, `processing → cancelled`.
- Статусы `completed` и `cancelled` конечные.

## Архитектура

```text
HTTP → handler → service → repository → PostgreSQL
```

```text
cmd/                          точки входа: api, catalog, cart, gateway, migrate
internal/order/               модель заказа, правила переходов, интерфейс Repository
internal/service/             бизнес-логика заказов
internal/repository/postgres/ рабочее хранилище
internal/repository/memory/   хранилище из КР №1, теперь замена БД в тестах
internal/handler/             REST и gRPC сервиса заказов
internal/catalog/             сервис каталога
internal/cart/                сервис корзины
internal/auth/                пользователи, пароли, JWT
internal/gateway/             HTTP-шлюз для покупателя
internal/httpx, grpcx/        общие middleware, формат ошибок, настройка gRPC
internal/db/                  подключение к PostgreSQL, временная база для тестов
internal/server/              запуск и корректная остановка
migrations/  proto/  gen/  docs/
```

**Транзакции.** Их открывает репозиторий через `pgx.BeginFunc`. Создание записывает заказ, позиции и первую запись истории. Смена статуса обновляет заказ и добавляет запись истории. При любой ошибке откатывается всё.

**Параллельная смена статуса.** Сервис проверяет переход, а репозиторий выполняет `UPDATE ... WHERE id = $2 AND status = $3`. Если другой запрос успел раньше, обновится ноль строк и клиент получит 409.

**Контекст.** `r.Context()` получает дедлайн `REQUEST_TIMEOUT` и проходит через service и repository до SQL. При отмене запроса или истечении времени `pgx` прерывает запрос, а PostgreSQL откатывает транзакцию.

**Остановка.** После SIGINT или SIGTERM сервер перестаёт принимать соединения и ждёт активные запросы не дольше `SHUTDOWN_TIMEOUT`. Затем он отменяет оставшиеся и закрывает пул БД.

**Логи.** Сервисы пишут JSON через `log/slog`. Поле `request_id` одинаково во всех сервисах, через которые прошёл запрос.

### Схема базы заказов

```mermaid
erDiagram
    orders ||--|{ order_items : "содержит"
    orders ||--|{ order_status_history : "имеет историю"
    orders {
        bigint id PK
        text status "CHECK: четыре статуса"
        bigint total_price "CHECK: больше 0"
        timestamptz created_at
        text idempotency_key UK "только для корзины"
    }
    order_items {
        bigint order_id PK, FK
        integer position PK
        text name "CHECK: не пустое"
        bigint quantity "CHECK: больше 0"
        bigint price "CHECK: больше 0"
    }
    order_status_history {
        bigint id PK
        bigint order_id FK
        text status "CHECK: четыре статуса"
        timestamptz changed_at
    }
```

- Внешние ключи не дают сохранить позицию или запись истории без заказа.
- `CHECK` повторяют правила сервиса и защищают данные от записи в обход приложения.
- Первичный ключ `(order_id, position)` сохраняет порядок позиций и ускоряет их выборку по заказу.
- Индекс `(order_id, id)` в истории нужен запросу `WHERE order_id = $1 ORDER BY id`. PostgreSQL не создаёт индекс по внешнему ключу сам.

## Расширения

```mermaid
flowchart LR
    client[Покупатель] -->|HTTP и JWT :8081| gateway
    operator[Оператор] -->|HTTP :8080| api
    gateway -->|gRPC| catalog
    gateway -->|gRPC| cart
    cart -->|gRPC| catalog
    cart -->|gRPC CreateOrder| api
    api --> db1[(orders)]
    catalog --> db2[(catalog)]
    cart --> db3[(cart)]
    gateway --> db4[(gateway)]
```

### Docker Compose

Одна команда собирает образы, создаёт четыре базы, применяет миграции и запускает сервисы. Перед этим остановите `go run ./cmd/api`, если он занимает порт 8080.

```bash
cp .env.example .env
docker compose up -d --build
docker compose ps
scripts/demo.sh orders
scripts/demo.sh cart
```

Swagger UI шлюза: <http://localhost:8081/swagger/index.html>

Команда `docker compose down` останавливает сервисы и сохраняет данные. Команда `docker compose down -v` удаляет и данные.

Dockerfile собирает один образ со всеми программами. Процессы работают от непривилегированного пользователя. Образ можно собрать и запустить отдельно, если PostgreSQL из Compose работает, миграции применены, а порт 8080 свободен:

```bash
docker build -t order-service .
docker run --rm -p 8080:8080 --network order-service_default \
  -e DATABASE_URL="postgres://app:$POSTGRES_PASSWORD@postgres:5432/orders?sslmode=disable" \
  order-service
```

### JWT

Шлюз регистрирует пользователей, хранит хеши bcrypt и выдаёт токены HS256. Все маршруты `/api/v1/cart` требуют токен, ID покупателя берётся только из него.

```bash
API=http://localhost:8081/api/v1
USER_JSON='{"username":"alice","password":"correct-horse"}'

curl -i "$API/cart"      # 401
curl -i -X POST "$API/auth/register" -H 'Content-Type: application/json' -d "$USER_JSON"
curl -i -X POST "$API/auth/login" -H 'Content-Type: application/json' -d "$USER_JSON"
TOKEN='подставьте access_token из ответа'
curl -i "$API/cart" -H "Authorization: Bearer $TOKEN"      # 200
```

Сервис заказов на порту 8080 работает без токена, потому что контракт КР №1 его не предусматривает.

### Каталог, корзина и gRPC через шлюз

| Метод | Путь шлюза | Вызов gRPC |
| --- | --- | --- |
| GET | `/api/v1/products` | `CatalogService.ListProducts` |
| GET | `/api/v1/cart` | `CartService.GetCart` |
| PUT | `/api/v1/cart/items/{product_id}` | `CartService.SetItem` |
| DELETE | `/api/v1/cart/items/{product_id}` | `CartService.RemoveItem` |
| POST | `/api/v1/cart/checkout` | `CartService.Checkout`, затем `OrderService.CreateOrder` |

```bash
curl -i "$API/products"
curl -i -X PUT "$API/cart/items/1" -H "Authorization: Bearer $TOKEN" \
  -H 'Content-Type: application/json' -d '{"quantity":2}'
curl -i -X POST "$API/cart/checkout" -H "Authorization: Bearer $TOKEN"      # 201
curl -i -X POST "$API/cart/checkout" -H "Authorization: Bearer $TOKEN"      # 409, корзина пуста
```

Созданный заказ доступен в сервисе заказов: `curl http://localhost:8080/api/v1/orders`.

### Почему сервисы разделены так

- **Заказы.** Заказ хранит название и цену на момент покупки, поэтому не зависит от каталога. Сервис работает и без остальных.
- **Каталог.** Он один владеет названиями и ценами. Корзина хранит только ID и количество, а цену спрашивает при каждом чтении.
- **Корзина.** Её данные временные и часто меняются. Её сбой не мешает читать заказы и менять их статус.
- **Шлюз.** Он принимает внешний HTTP, проверяет токены и переводит запросы в gRPC. Отдельного сервиса авторизации нет, потому что токены нужны только шлюзу.

У каждого сервиса своя база, и чужие таблицы он не читает. Поэтому оформление корзины нельзя выполнить одной транзакцией. На время оформления строка корзины заблокирована, и её изменения ждут. Корзина передаёт в `CreateOrder` ключ идемпотентности, который меняется при каждом изменении корзины. Если корзина не очистилась после создания заказа, повторное оформление вернёт тот же заказ.

### Proto-контракты

Контракты лежат в [proto](proto), сгенерированный код в `gen`. Проверка и генерация:

```bash
make proto      # buf lint и buf generate
make swagger    # обе спецификации Swagger
```

Команды сами скачивают инструменты нужных версий. Если контракты не менялись, `git status` после них остаётся чистым.
