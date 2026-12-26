#!/usr/bin/env bash
set -euo pipefail

ORDERS_URL="${ORDERS_URL:-http://localhost:8080}"
GATEWAY_URL="${GATEWAY_URL:-http://localhost:8081}"
BODY=''

request() {
  local expected=$1 method=$2 url=$3 response code
  shift 3
  response=$(curl -sS -X "$method" "$url" -w $'\n%{http_code}' "$@")
  code=${response##*$'\n'}
  BODY=${response%$'\n'*}
  printf '%-6s %s\n  %s %s\n' "$method" "$url" "$code" "$BODY"
  if [ "$code" != "$expected" ]; then
    echo "expected HTTP $expected, got $code" >&2
    exit 1
  fi
}

field() {
  printf '%s' "$BODY" | sed -E "s/.*\"$1\":\"?([^\",}]+).*/\1/"
}

orders_demo() {
  local orders="$ORDERS_URL/api/v1/orders" json='Content-Type: application/json' id
  request 200 GET "$ORDERS_URL/health"
  request 201 POST "$orders" -H "$json" -d '{"items":[{"name":"Keyboard","quantity":2,"price":150000}]}'
  id=$(printf '%s' "$BODY" | sed -E 's/^\{"id":([0-9]+).*/\1/')
  request 200 GET "$orders"
  request 200 GET "$orders/$id"
  request 200 PATCH "$orders/$id/status" -H "$json" -d '{"status":"processing"}'
  request 200 PATCH "$orders/$id/status" -H "$json" -d '{"status":"completed"}'
  request 200 GET "$orders/$id/history"
  request 409 PATCH "$orders/$id/status" -H "$json" -d '{"status":"cancelled"}'
  request 200 GET "$orders/$id/history"
  request 400 POST "$orders" -H "$json" -d '{"items":[]}'
  request 404 GET "$orders/999999999"
  echo "Order $id is stored. Restart the service and repeat:"
  echo "  curl -i $orders/$id"
  echo "  curl -i $orders/$id/history"
}

cart_demo() {
  local api="$GATEWAY_URL/api/v1" json='Content-Type: application/json' user credentials token
  user="demo_$(date +%s)"
  credentials="{\"username\":\"$user\",\"password\":\"demo-password\"}"
  request 200 GET "$api/products"
  request 401 GET "$api/cart"
  request 201 POST "$api/auth/register" -H "$json" -d "$credentials"
  request 200 POST "$api/auth/login" -H "$json" -d "$credentials"
  token="Authorization: Bearer $(field access_token)"
  request 200 PUT "$api/cart/items/1" -H "$token" -H "$json" -d '{"quantity":2}'
  request 200 PUT "$api/cart/items/2" -H "$token" -H "$json" -d '{"quantity":1}'
  request 404 PUT "$api/cart/items/999" -H "$token" -H "$json" -d '{"quantity":1}'
  request 200 GET "$api/cart" -H "$token"
  request 201 POST "$api/cart/checkout" -H "$token"
  request 409 POST "$api/cart/checkout" -H "$token"
}

case "${1:-}" in
  orders) orders_demo ;;
  cart) cart_demo ;;
  *) echo "usage: $0 orders|cart" >&2; exit 2 ;;
esac
