[Документация](README.md) · [Главная](../README.md)

# Структура проекта

- [main.go](../main.go) — порт, подготовка индекса, запуск и остановка HTTP-сервера.
- [internal/houses](../internal/houses) — разбор адресов и поиск.
- [internal/houses/dataset](../internal/houses/dataset) — сжатая база и условия её использования.
- [internal/httpapi](../internal/httpapi) — HTTP API и Dialogflow.
- [openapi.yml](../openapi.yml) — контракт работающих маршрутов.
- [Dockerfile](../Dockerfile) — сборка исполняемого файла и контейнера.

Тесты находятся рядом с кодом в файлах `*_test.go`.
