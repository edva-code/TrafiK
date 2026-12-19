package api

import (
	"encoding/json"
	"io"
	"net/http"
	"strconv"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/query"
	"github.com/edva-code/TrafiK/internal/util"
)

func (a *API) insertRecord(w http.ResponseWriter, r *http.Request) {
	rec, err := intakeRecord(r)
	if err != nil {
		a.respondError(w, err)
		return
	}

	var key string
	err = a.db.Update(r.Context(), func(tx *engine.Tx) error {
		c, err := tx.Collection(r.PathValue("collection"))
		if err != nil {
			return err
		}
		key, err = codec.PrimaryKey(rec, c.PrimaryField)
		if err != nil {
			return err
		}
		return tx.Insert(r.PathValue("collection"), rec)
	})
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", 1)
	a.respondJSON(w, http.StatusCreated, struct {
		Inserted   int    `json:"inserted"`
		PrimaryKey string `json:"primaryKey"`
	}{Inserted: 1, PrimaryKey: key})
}

func (a *API) queryRecords(w http.ResponseWriter, r *http.Request) {
	offset, limit, err := parsePage(r)
	if err != nil {
		a.respondError(w, err)
		return
	}
	node, err := parseQuery(r)
	if err != nil {
		a.respondError(w, err)
		return
	}

	result, err := a.db.Query(r.Context(), r.PathValue("collection"), query.NewSelector(node), offset, limit)
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, result.Plan, result.Total)
	records := make([]json.RawMessage, len(result.Records))
	for i, record := range result.Records {
		records[i] = json.RawMessage(record)
	}
	a.respondJSON(w, http.StatusOK, struct {
		Total   int               `json:"total"`
		Limit   int               `json:"limit"`
		Offset  int               `json:"offset"`
		Plan    string            `json:"plan"`
		Records []json.RawMessage `json:"records"`
	}{
		Total:   result.Total,
		Limit:   limit,
		Offset:  offset,
		Plan:    result.Plan,
		Records: records,
	})
}

func (a *API) replaceRecord(w http.ResponseWriter, r *http.Request) {
	rec, err := intakeRecord(r)
	if err != nil {
		a.respondError(w, err)
		return
	}

	var key string
	err = a.db.Update(r.Context(), func(tx *engine.Tx) error {
		c, err := tx.Collection(r.PathValue("collection"))
		if err != nil {
			return err
		}
		key, err = codec.PrimaryKey(rec, c.PrimaryField)
		if err != nil {
			return err
		}
		return tx.Replace(r.PathValue("collection"), rec)
	})
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", 1)
	a.respondJSON(w, http.StatusOK, struct {
		Updated    int    `json:"updated"`
		PrimaryKey string `json:"primaryKey"`
	}{Updated: 1, PrimaryKey: key})
}

func (a *API) deleteRecords(w http.ResponseWriter, r *http.Request) {
	node, err := parseQuery(r)
	if err != nil {
		a.respondError(w, err)
		return
	}
	if _, ok := r.URL.Query()["query"]; !ok {
		a.respondError(w, util.ErrMissingQuery())
		return
	}

	deleted, err := a.db.DeleteWhere(r.Context(), r.PathValue("collection"), query.NewSelector(node))
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", deleted)
	a.respondJSON(w, http.StatusOK, struct {
		Deleted int `json:"deleted"`
	}{Deleted: deleted})
}

func intakeRecord(r *http.Request) (codec.Record, error) {
	if r.Body == nil {
		return codec.Intake(nil)
	}

	body, err := io.ReadAll(r.Body)
	if err != nil {
		return codec.Record{}, util.ErrInvalidJSON(err.Error())
	}
	return codec.Intake(body)
}

func parseQuery(r *http.Request) (query.Node, error) {
	values, ok := r.URL.Query()["query"]
	if !ok {
		return nil, nil
	}
	return query.Parse(values[0])
}

func parsePage(r *http.Request) (offset, limit int, err error) {
	limit = 100
	params := r.URL.Query()
	if values, ok := params["limit"]; ok {
		value := values[0]
		limit, err = strconv.Atoi(value)
		if err != nil || limit < 1 || limit > engine.MaxLimit {
			return 0, 0, util.ErrInvalidParameter("limit must be between 1 and 10000")
		}
	}
	if values, ok := params["offset"]; ok {
		value := values[0]
		offset, err = strconv.Atoi(value)
		if err != nil || offset < 0 {
			return 0, 0, util.ErrInvalidParameter("offset must not be negative")
		}
	}
	return offset, limit, nil
}
