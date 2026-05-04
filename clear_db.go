package main

import (
    "database/sql"
    "log"
    _ "github.com/mattn/go-sqlite3"
)

func main() {
    db, err := sql.Open("sqlite3", "./forum.db")
    if err != nil {
        log.Fatal(err)
    }
    defer db.Close()

    queries := []string{
        "DELETE FROM likes;",
        "DELETE FROM comments;",
        "DELETE FROM posts;",
        "DELETE FROM sessions;",
        "DELETE FROM users;",
        "DELETE FROM sqlite_sequence WHERE name IN ('users', 'posts', 'comments', 'likes');",
    }

    for _, q := range queries {
        _, err := db.Exec(q)
        if err != nil {
            log.Printf("Ошибка при выполнении %s: %v", q, err)
        }
    }
    log.Println("База данных успешно очищена! Теперь всё с чистого листа.")
}
