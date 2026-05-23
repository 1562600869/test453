package main

import (
	"database/sql"
	"encoding/csv"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"math"
	"net/http"
	"strconv"
	"strings"
	"time"

	_ "github.com/mattn/go-sqlite3"
)

type Deck struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	CardCount int    `json:"card_count,omitempty"`
}

type Card struct {
	ID            int64   `json:"id"`
	Front         string  `json:"front"`
	Back          string  `json:"back"`
	Tags          string  `json:"tags"`
	DeckID        int64   `json:"deck_id"`
	EF            float64 `json:"ef"`
	Interval      int     `json:"interval"`
	Repetitions   int     `json:"repetitions"`
	DueDate       string  `json:"due_date"`
	LastReviewed  string  `json:"last_reviewed,omitempty"`
	CreatedAt     string  `json:"created_at"`
}

type ReviewRecord struct {
	ID         int64  `json:"id"`
	CardID     int64  `json:"card_id"`
	Score      int    `json:"score"`
	ReviewedAt string `json:"reviewed_at"`
}

type Stats struct {
	TodayReviews    int `json:"today_reviews"`
	TotalReviews    int `json:"total_reviews"`
	MemorizedCards  int `json:"memorized_cards"`
	StreakDays      int `json:"streak_days"`
	TotalCards      int `json:"total_cards"`
	DueToday        int `json:"due_today"`
}

const (
	initialEF       = 2.5
	minEF           = 1.3
	initialInterval = 1
	memorizedDays   = 21
)

var db *sql.DB

func initDB() {
	var err error
	db, err = sql.Open("sqlite3", "./flashcards.db")
	if err != nil {
		log.Fatal(err)
	}

	_, err = db.Exec(`
		CREATE TABLE IF NOT EXISTS decks (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			name TEXT NOT NULL UNIQUE,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP
		);

		CREATE TABLE IF NOT EXISTS cards (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			front TEXT NOT NULL,
			back TEXT NOT NULL,
			tags TEXT DEFAULT '',
			deck_id INTEGER DEFAULT 0,
			ef REAL DEFAULT 2.5,
			interval INTEGER DEFAULT 1,
			repetitions INTEGER DEFAULT 0,
			due_date DATE DEFAULT CURRENT_DATE,
			last_reviewed DATETIME,
			created_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (deck_id) REFERENCES decks(id) ON DELETE SET DEFAULT
		);

		CREATE TABLE IF NOT EXISTS review_records (
			id INTEGER PRIMARY KEY AUTOINCREMENT,
			card_id INTEGER NOT NULL,
			score INTEGER NOT NULL,
			reviewed_at DATETIME DEFAULT CURRENT_TIMESTAMP,
			FOREIGN KEY (card_id) REFERENCES cards(id) ON DELETE CASCADE
		);

		CREATE INDEX IF NOT EXISTS idx_cards_due ON cards(due_date);
		CREATE INDEX IF NOT EXISTS idx_cards_deck ON cards(deck_id);
		CREATE INDEX IF NOT EXISTS idx_reviews_date ON review_records(DATE(reviewed_at));
	`)
	if err != nil {
		log.Fatal(err)
	}

	_, err = db.Exec("INSERT OR IGNORE INTO decks (id, name) VALUES (0, '默认卡组')")
	if err != nil {
		log.Fatal(err)
	}
}

func sm2Review(card *Card, score int) {
	if score < 3 {
		card.Repetitions = 0
		card.Interval = initialInterval
	} else {
		if card.Repetitions == 0 {
			card.Interval = initialInterval
		} else if card.Repetitions == 1 {
			card.Interval = 6
		} else {
			card.Interval = int(math.Round(float64(card.Interval) * card.EF))
		}
		card.Repetitions++
	}

	newEF := card.EF + (0.1 - float64(5-score)*(0.08+float64(5-score)*0.02))
	if newEF < minEF {
		newEF = minEF
	}
	card.EF = newEF

	due := time.Now().AddDate(0, 0, card.Interval)
	card.DueDate = due.Format("2006-01-02")
	card.LastReviewed = time.Now().Format("2006-01-02 15:04:05")
}

func jsonResponse(w http.ResponseWriter, data interface{}, status int) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(data)
}

func errorResponse(w http.ResponseWriter, message string, status int) {
	jsonResponse(w, map[string]string{"error": message}, status)
}

func getDecks(w http.ResponseWriter, r *http.Request) {
	rows, err := db.Query(`
		SELECT d.id, d.name, d.created_at, COUNT(c.id) 
		FROM decks d 
		LEFT JOIN cards c ON d.id = c.deck_id 
		GROUP BY d.id 
		ORDER BY d.id
	`)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	decks := []Deck{}
	for rows.Next() {
		var d Deck
		err := rows.Scan(&d.ID, &d.Name, &d.CreatedAt, &d.CardCount)
		if err != nil {
			errorResponse(w, err.Error(), http.StatusInternalServerError)
			return
		}
		decks = append(decks, d)
	}
	jsonResponse(w, decks, http.StatusOK)
}

func createDeck(w http.ResponseWriter, r *http.Request) {
	var d Deck
	if err := json.NewDecoder(r.Body).Decode(&d); err != nil {
		errorResponse(w, "无效的请求数据", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(d.Name) == "" {
		errorResponse(w, "卡组名称不能为空", http.StatusBadRequest)
		return
	}

	result, err := db.Exec("INSERT INTO decks (name) VALUES (?)", d.Name)
	if err != nil {
		if strings.Contains(err.Error(), "UNIQUE") {
			errorResponse(w, "卡组名称已存在", http.StatusBadRequest)
			return
		}
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}

	d.ID, _ = result.LastInsertId()
	d.CreatedAt = time.Now().Format("2006-01-02 15:04:05")
	jsonResponse(w, d, http.StatusCreated)
}

func deleteDeck(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		errorResponse(w, "无效的卡组ID", http.StatusBadRequest)
		return
	}
	if id == 0 {
		errorResponse(w, "不能删除默认卡组", http.StatusBadRequest)
		return
	}

	_, err = db.Exec("DELETE FROM decks WHERE id = ?", id)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	jsonResponse(w, map[string]string{"message": "删除成功"}, http.StatusOK)
}

func getCards(w http.ResponseWriter, r *http.Request) {
	deckIDStr := r.URL.Query().Get("deck_id")
	query := `
		SELECT id, front, back, tags, deck_id, ef, interval, repetitions, due_date, last_reviewed, created_at 
		FROM cards 
		WHERE 1=1
	`
	args := []interface{}{}

	if deckIDStr != "" {
		query += " AND deck_id = ?"
		id, _ := strconv.ParseInt(deckIDStr, 10, 64)
		args = append(args, id)
	}

	query += " ORDER BY id DESC LIMIT 500"

	rows, err := db.Query(query, args...)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	cards := []Card{}
	for rows.Next() {
		var c Card
		var lastReviewed sql.NullString
		err := rows.Scan(&c.ID, &c.Front, &c.Back, &c.Tags, &c.DeckID, &c.EF,
			&c.Interval, &c.Repetitions, &c.DueDate, &lastReviewed, &c.CreatedAt)
		if err != nil {
			errorResponse(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if lastReviewed.Valid {
			c.LastReviewed = lastReviewed.String
		}
		cards = append(cards, c)
	}
	jsonResponse(w, cards, http.StatusOK)
}

func createCard(w http.ResponseWriter, r *http.Request) {
	var c Card
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		errorResponse(w, "无效的请求数据", http.StatusBadRequest)
		return
	}
	if strings.TrimSpace(c.Front) == "" || strings.TrimSpace(c.Back) == "" {
		errorResponse(w, "正面和背面不能为空", http.StatusBadRequest)
		return
	}

	result, err := db.Exec(`
		INSERT INTO cards (front, back, tags, deck_id, ef, interval, repetitions, due_date)
		VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_DATE)
	`, c.Front, c.Back, c.Tags, c.DeckID, initialEF, initialInterval, 0)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}

	c.ID, _ = result.LastInsertId()
	c.EF = initialEF
	c.Interval = initialInterval
	c.Repetitions = 0
	c.DueDate = time.Now().Format("2006-01-02")
	c.CreatedAt = time.Now().Format("2006-01-02 15:04:05")
	jsonResponse(w, c, http.StatusCreated)
}

func updateCard(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		errorResponse(w, "无效的词卡ID", http.StatusBadRequest)
		return
	}

	var c Card
	if err := json.NewDecoder(r.Body).Decode(&c); err != nil {
		errorResponse(w, "无效的请求数据", http.StatusBadRequest)
		return
	}

	_, err = db.Exec("UPDATE cards SET front=?, back=?, tags=?, deck_id=? WHERE id=?",
		c.Front, c.Back, c.Tags, c.DeckID, id)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	jsonResponse(w, map[string]string{"message": "更新成功"}, http.StatusOK)
}

func deleteCard(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		errorResponse(w, "无效的词卡ID", http.StatusBadRequest)
		return
	}

	_, err = db.Exec("DELETE FROM cards WHERE id = ?", id)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	jsonResponse(w, map[string]string{"message": "删除成功"}, http.StatusOK)
}

func getDueCards(w http.ResponseWriter, r *http.Request) {
	deckIDStr := r.URL.Query().Get("deck_id")
	today := time.Now().Format("2006-01-02")

	query := `
		SELECT id, front, back, tags, deck_id, ef, interval, repetitions, due_date, last_reviewed, created_at 
		FROM cards 
		WHERE due_date <= ?
	`
	args := []interface{}{today}

	if deckIDStr != "" {
		query += " AND deck_id = ?"
		id, _ := strconv.ParseInt(deckIDStr, 10, 64)
		args = append(args, id)
	}

	query += " ORDER BY ef ASC, repetitions ASC LIMIT 100"

	rows, err := db.Query(query, args...)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer rows.Close()

	cards := []Card{}
	for rows.Next() {
		var c Card
		var lastReviewed sql.NullString
		err := rows.Scan(&c.ID, &c.Front, &c.Back, &c.Tags, &c.DeckID, &c.EF,
			&c.Interval, &c.Repetitions, &c.DueDate, &lastReviewed, &c.CreatedAt)
		if err != nil {
			errorResponse(w, err.Error(), http.StatusInternalServerError)
			return
		}
		if lastReviewed.Valid {
			c.LastReviewed = lastReviewed.String
		}
		cards = append(cards, c)
	}
	jsonResponse(w, cards, http.StatusOK)
}

func reviewCard(w http.ResponseWriter, r *http.Request) {
	idStr := r.PathValue("id")
	id, err := strconv.ParseInt(idStr, 10, 64)
	if err != nil {
		errorResponse(w, "无效的词卡ID", http.StatusBadRequest)
		return
	}

	var req struct {
		Score int `json:"score"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		errorResponse(w, "无效的请求数据", http.StatusBadRequest)
		return
	}
	if req.Score < 1 || req.Score > 5 {
		errorResponse(w, "分数必须在1-5之间", http.StatusBadRequest)
		return
	}

	tx, err := db.Begin()
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	defer tx.Rollback()

	var c Card
	var lastReviewed sql.NullString
	err = tx.QueryRow(`
		SELECT id, front, back, tags, deck_id, ef, interval, repetitions, due_date, last_reviewed, created_at 
		FROM cards WHERE id = ?
	`, id).Scan(&c.ID, &c.Front, &c.Back, &c.Tags, &c.DeckID, &c.EF,
		&c.Interval, &c.Repetitions, &c.DueDate, &lastReviewed, &c.CreatedAt)
	if err != nil {
		if err == sql.ErrNoRows {
			errorResponse(w, "词卡不存在", http.StatusNotFound)
			return
		}
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}
	if lastReviewed.Valid {
		c.LastReviewed = lastReviewed.String
	}

	sm2Review(&c, req.Score)

	_, err = tx.Exec(`
		UPDATE cards SET ef=?, interval=?, repetitions=?, due_date=?, last_reviewed=? 
		WHERE id=?
	`, c.EF, c.Interval, c.Repetitions, c.DueDate, c.LastReviewed, c.ID)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}

	_, err = tx.Exec("INSERT INTO review_records (card_id, score) VALUES (?, ?)", c.ID, req.Score)
	if err != nil {
		errorResponse(w, err.Error(), http.StatusInternalServerError)
		return
	}

	tx.Commit()
	jsonResponse(w, c, http.StatusOK)
}

func importCSV(w http.ResponseWriter, r *http.Request) {
	deckIDStr := r.URL.Query().Get("deck_id")
	deckID := int64(0)
	if deckIDStr != "" {
		deckID, _ = strconv.ParseInt(deckIDStr, 10, 64)
	}

	file, _, err := r.FormFile("file")
	if err != nil {
		errorResponse(w, "请上传CSV文件", http.StatusBadRequest)
		return
	}
	defer file.Close()

	reader := csv.NewReader(file)
	reader.FieldsPerRecord = -1
	reader.LazyQuotes = true
	reader.TrimLeadingSpace = true

	count := 0
	for {
		record, err := reader.Read()
		if err == io.EOF {
			break
		}
		if err != nil {
			continue
		}
		if len(record) < 2 {
			continue
		}

		front := strings.TrimSpace(record[0])
		back := strings.TrimSpace(record[1])
		tags := ""
		if len(record) >= 3 {
			tags = strings.TrimSpace(record[2])
		}

		if front == "" || back == "" {
			continue
		}

		_, err = db.Exec(`
			INSERT INTO cards (front, back, tags, deck_id, ef, interval, repetitions, due_date)
			VALUES (?, ?, ?, ?, ?, ?, ?, CURRENT_DATE)
		`, front, back, tags, deckID, initialEF, initialInterval, 0)
		if err != nil {
			continue
		}
		count++
	}

	jsonResponse(w, map[string]int{"imported": count}, http.StatusOK)
}

func getStats(w http.ResponseWriter, r *http.Request) {
	var stats Stats
	today := time.Now().Format("2006-01-02")

	db.QueryRow("SELECT COUNT(*) FROM review_records WHERE DATE(reviewed_at) = ?", today).Scan(&stats.TodayReviews)
	db.QueryRow("SELECT COUNT(*) FROM review_records").Scan(&stats.TotalReviews)
	db.QueryRow("SELECT COUNT(*) FROM cards WHERE interval >= ?", memorizedDays).Scan(&stats.MemorizedCards)
	db.QueryRow("SELECT COUNT(*) FROM cards").Scan(&stats.TotalCards)
	db.QueryRow("SELECT COUNT(*) FROM cards WHERE due_date <= ?", today).Scan(&stats.DueToday)

	sixtyDaysAgo := time.Now().AddDate(0, 0, -60).Format("2006-01-02")
	rows, err := db.Query(`
		SELECT DISTINCT DATE(reviewed_at) as d 
		FROM review_records 
		WHERE DATE(reviewed_at) >= ? 
		ORDER BY d DESC
	`, sixtyDaysAgo)
	if err == nil {
		defer rows.Close()
		dateSet := make(map[string]bool)
		for rows.Next() {
			var d string
			rows.Scan(&d)
			dateSet[d] = true
		}

		streak := 0
		current := time.Now()
		for i := 0; i < 60; i++ {
			dateStr := current.Format("2006-01-02")
			if dateSet[dateStr] {
				streak++
				current = current.AddDate(0, 0, -1)
			} else {
				break
			}
		}
		stats.StreakDays = streak
	}

	jsonResponse(w, stats, http.StatusOK)
}

func main() {
	initDB()
	defer db.Close()

	fs := http.FileServer(http.Dir("./static"))
	http.Handle("/", fs)

	http.HandleFunc("GET /api/decks", getDecks)
	http.HandleFunc("POST /api/decks", createDeck)
	http.HandleFunc("DELETE /api/decks/{id}", deleteDeck)

	http.HandleFunc("GET /api/cards", getCards)
	http.HandleFunc("POST /api/cards", createCard)
	http.HandleFunc("PUT /api/cards/{id}", updateCard)
	http.HandleFunc("DELETE /api/cards/{id}", deleteCard)

	http.HandleFunc("GET /api/cards/due", getDueCards)
	http.HandleFunc("POST /api/cards/{id}/review", reviewCard)

	http.HandleFunc("POST /api/import", importCSV)

	http.HandleFunc("GET /api/stats", getStats)

	fmt.Println("词汇闪卡系统启动在 http://localhost:8080")
	log.Fatal(http.ListenAndServe(":8080", nil))
}
