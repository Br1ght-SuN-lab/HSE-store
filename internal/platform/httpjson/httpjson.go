package httpjson

import (
	"encoding/json"
	"io"
	"mime"
	"net/http"
)

func Write(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}

func Error(w http.ResponseWriter, status int, message string) {
	Write(w, status, map[string]string{"error": message})
}

func Read(w http.ResponseWriter, r *http.Request, dest any) bool {
	mediaType, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if mediaType != "application/json" {
		Error(w, http.StatusUnsupportedMediaType, "Ожидается Content-Type: application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<20))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(dest); err != nil {
		Error(w, http.StatusBadRequest, "Некорректный JSON или слишком большой запрос")
		return false
	}
	var extra any
	if err := decoder.Decode(&extra); err != io.EOF {
		Error(w, http.StatusBadRequest, "Ожидается один JSON-объект")
		return false
	}
	return true
}
