package main

import (
	"database/sql"
	"fmt"
	"forum/internal"
	"github.com/google/uuid"
	"golang.org/x/crypto/bcrypt"
	"html/template"
	"io"
	"log"
	"net/http"
	"os"
	"time"
)

var db *sql.DB

type Comment struct{ ID, Likes, Dislikes int; Username, Content string }
type Post struct {
	ID, Likes, Dislikes int
	Title, Content, Category, ImageURL string
	Comments []Comment
}

func render(w http.ResponseWriter, name string, data interface{}) {
	t, err := template.ParseFiles("templates/" + name + ".html")
	if err != nil {
		http.Error(w, "500 Internal Error", 500)
		return
	}
	t.Execute(w, data)
}

func main() {
	var err error
	if db, err = internal.InitDB(); err != nil { log.Fatal(err) }
	defer db.Close()
	os.MkdirAll("./uploads", 0755)
	http.Handle("/uploads/", http.StripPrefix("/uploads/", http.FileServer(http.Dir("./uploads"))))
	http.HandleFunc("/", homeHandler)
	http.HandleFunc("/register", registerHandler)
	http.HandleFunc("/login", loginHandler)
	http.HandleFunc("/create-post", createPostHandler)
	http.HandleFunc("/comment", commentHandler)
	http.HandleFunc("/like", likeHandler)
	fmt.Println("Server: http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}

func homeHandler(w http.ResponseWriter, r *http.Request) {
	if r.URL.Path != "/" { http.Error(w, "404 Not Found", 404); return }
	uID, _ := getUserIDBySession(r)
	f, cat := r.URL.Query().Get("filter"), r.URL.Query().Get("category")
	q := `SELECT p.id, p.title, p.content, p.category, COALESCE(p.image_url, ''),
		(SELECT COUNT(*) FROM likes WHERE post_id=p.id AND comment_id IS NULL AND type=1),
		(SELECT COUNT(*) FROM likes WHERE post_id=p.id AND comment_id IS NULL AND type=-1) FROM posts p WHERE 1=1`
	var args []interface{}
	if cat != "" { q += " AND p.category=?"; args = append(args, cat) }
	if uID != 0 {
		if f == "created" { q += " AND p.user_id=?"; args = append(args, uID)
		} else if f == "liked" { q += " AND p.id IN (SELECT post_id FROM likes WHERE user_id=? AND type=1 AND comment_id IS NULL)"; args = append(args, uID) }
	}
	rows, err := db.Query(q, args...)
	if err != nil { http.Error(w, "500 Error", 500); return }
	defer rows.Close()
	var posts []Post
	for rows.Next() {
		var p Post
		rows.Scan(&p.ID, &p.Title, &p.Content, &p.Category, &p.ImageURL, &p.Likes, &p.Dislikes)
		cRows, _ := db.Query(`SELECT c.id, u.username, c.content, (SELECT COUNT(*) FROM likes WHERE comment_id=c.id AND type=1),
			(SELECT COUNT(*) FROM likes WHERE comment_id=c.id AND type=-1) FROM comments c JOIN users u ON c.user_id=u.id WHERE c.post_id=?`, p.ID)
		for cRows.Next() {
			var c Comment
			cRows.Scan(&c.ID, &c.Username, &c.Content, &c.Likes, &c.Dislikes)
			p.Comments = append(p.Comments, c)
		}
		cRows.Close()
		posts = append(posts, p)
	}
	render(w, "index", struct{ Posts []Post; IsLogged bool }{posts, uID != 0})
}

func registerHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" { render(w, "register", nil); return }
	if r.Method != "POST" { http.Error(w, "405 Method Not Allowed", 405); return }
	email, user, pass := r.FormValue("email"), r.FormValue("username"), r.FormValue("password")
	if email == "" || user == "" || pass == "" { http.Error(w, "400 Bad Request", 400); return }
	h, _ := bcrypt.GenerateFromPassword([]byte(pass), 10)
	if _, err := db.Exec("INSERT INTO users (email, username, password) VALUES (?, ?, ?)", email, user, string(h)); err != nil {
		http.Redirect(w, r, "/register?error=Exists", 303); return
	}
	http.Redirect(w, r, "/login", 303)
}

func loginHandler(w http.ResponseWriter, r *http.Request) {
	if r.Method == "GET" { render(w, "login", r.URL.Query().Get("error")); return }
	if r.Method != "POST" { http.Error(w, "405 Method Not Allowed", 405); return }
	var u struct{ id int; pass string }
	if err := db.QueryRow("SELECT id, password FROM users WHERE username=? OR email=?", r.FormValue("login"), r.FormValue("login")).Scan(&u.id, &u.pass); err != nil ||
		bcrypt.CompareHashAndPassword([]byte(u.pass), []byte(r.FormValue("password"))) != nil {
		http.Redirect(w, r, "/login?error=Invalid", 303); return
	}
	t, exp := uuid.New().String(), time.Now().Add(24*time.Hour)
	db.Exec("INSERT INTO sessions (id, user_id, expires) VALUES (?, ?, ?)", t, u.id, exp)
	http.SetCookie(w, &http.Cookie{Name: "session_token", Value: t, Expires: exp, Path: "/"})
	http.Redirect(w, r, "/", 303)
}

func createPostHandler(w http.ResponseWriter, r *http.Request) {
	uID, err := getUserIDBySession(r)
	if err != nil { http.Redirect(w, r, "/login", 303); return }
	if r.Method == "POST" {
		t, c := r.FormValue("title"), r.FormValue("content")
		if t == "" || c == "" { http.Error(w, "400 Bad Request", 400); return }
		var img string
		if file, h, err := r.FormFile("image"); err == nil {
			defer file.Close()
			img = "/uploads/" + uuid.New().String() + "_" + h.Filename
			dst, _ := os.Create("." + img); defer dst.Close(); io.Copy(dst, file)
		}
		db.Exec("INSERT INTO posts (user_id, title, content, category, image_url) VALUES (?,?,?,?,?)", uID, t, c, r.FormValue("category"), img)
		http.Redirect(w, r, "/", 303); return
	}
	render(w, "create_post", nil)
}

func commentHandler(w http.ResponseWriter, r *http.Request) {
	uID, err := getUserIDBySession(r)
	if r.Method != "POST" { http.Error(w, "405", 405); return }
	if err != nil { http.Error(w, "401", 401); return }
	if c := r.FormValue("content"); c != "" {
		db.Exec("INSERT INTO comments (post_id, user_id, content) VALUES (?,?,?)", r.FormValue("post_id"), uID, c)
	} else { http.Error(w, "400", 400); return }
	http.Redirect(w, r, "/", 303)
}

func likeHandler(w http.ResponseWriter, r *http.Request) {
	uID, err := getUserIDBySession(r)
	if r.Method != "POST" { http.Error(w, "405", 405); return }
	if err != nil { http.Error(w, "401", 401); return }
	pID, cID, vT := r.FormValue("post_id"), r.FormValue("comment_id"), r.FormValue("type")
	qS, qA := "SELECT type FROM likes WHERE user_id=? AND post_id=? AND comment_id IS NULL", []interface{}{uID, pID}
	if cID != "" { qS, qA = "SELECT type FROM likes WHERE user_id=? AND comment_id=?", []interface{}{uID, cID} }
	var oldT int
	if err := db.QueryRow(qS, qA...).Scan(&oldT); err == sql.ErrNoRows {
		if cID != "" { db.Exec("INSERT INTO likes (user_id, comment_id, type) VALUES (?,?,?)", uID, cID, vT)
		} else { db.Exec("INSERT INTO likes (user_id, post_id, type) VALUES (?,?,?)", uID, pID, vT) }
	} else if fmt.Sprint(oldT) == vT {
		if cID != "" { db.Exec("DELETE FROM likes WHERE user_id=? AND comment_id=?", uID, cID)
		} else { db.Exec("DELETE FROM likes WHERE user_id=? AND post_id=? AND comment_id IS NULL", uID, pID) }
	} else {
		if cID != "" { db.Exec("UPDATE likes SET type=? WHERE user_id=? AND comment_id=?", vT, uID, cID)
		} else { db.Exec("UPDATE likes SET type=? WHERE user_id=? AND post_id=? AND comment_id IS NULL", vT, uID, pID) }
	}
	http.Redirect(w, r, r.Header.Get("Referer"), 303)
}

func getUserIDBySession(r *http.Request) (int, error) {
	c, err := r.Cookie("session_token")
	if err != nil { return 0, err }
	var id int
	err = db.QueryRow("SELECT user_id FROM sessions WHERE id=? AND expires > ?", c.Value, time.Now()).Scan(&id)
	return id, err
}
