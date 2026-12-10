package api

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"

	"github.com/edva-code/TrafiK/internal/codec"
	"github.com/edva-code/TrafiK/internal/engine"
	"github.com/edva-code/TrafiK/internal/util"
)

type createCollectionRequest struct {
	Name         string `json:"name"`
	PrimaryField string `json:"primaryField"`
	BucketCount  uint32 `json:"bucketCount"`
}

type collectionResponse struct {
	Name         string `json:"name"`
	PrimaryField string `json:"primaryField"`
	BucketCount  uint32 `json:"bucketCount"`
	RecordCount  uint64 `json:"recordCount"`
}

func (a *API) createCollection(w http.ResponseWriter, r *http.Request) {
	var req createCollectionRequest
	if err := decodeJSON(r, &req); err != nil {
		a.respondError(w, err)
		return
	}

	c, err := a.db.CreateCollection(r.Context(), req.Name, req.PrimaryField, req.BucketCount)
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", 1)
	a.respondJSON(w, http.StatusCreated, struct {
		Created    int                `json:"created"`
		Collection collectionResponse `json:"collection"`
	}{
		Created:    1,
		Collection: collectionView(c.Name, c.PrimaryField, c.BucketCount, c.RecordCount),
	})
}

func (a *API) listCollections(w http.ResponseWriter, r *http.Request) {
	collections, err := a.db.ListCollections(r.Context())
	if err != nil {
		a.respondError(w, err)
		return
	}
	items := make([]collectionResponse, 0, len(collections))
	for _, c := range collections {
		items = append(items, collectionView(c.Name, c.PrimaryField, c.BucketCount, c.RecordCount))
	}
	setRequestLogFields(r, "", len(items))
	a.respondJSON(w, http.StatusOK, struct {
		Collections []collectionResponse `json:"collections"`
	}{Collections: items})
}

func (a *API) dropCollection(w http.ResponseWriter, r *http.Request) {
	if err := a.db.DropCollection(r.Context(), r.PathValue("name")); err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", 1)
	a.respondJSON(w, http.StatusOK, struct {
		Deleted int `json:"deleted"`
	}{Deleted: 1})
}

func (a *API) listIndexes(w http.ResponseWriter, r *http.Request) {
	c, err := a.collection(r, r.PathValue("name"))
	if err != nil {
		a.respondError(w, err)
		return
	}
	setRequestLogFields(r, "", 1)
	a.respondJSON(w, http.StatusOK, struct {
		Indexes []indexResponse `json:"indexes"`
	}{Indexes: []indexResponse{{Field: c.PrimaryField, IsPrimary: true}}})
}

type indexResponse struct {
	Field     string `json:"field"`
	IsPrimary bool   `json:"isPrimary"`
}

func (a *API) createIndex(w http.ResponseWriter, r *http.Request) {
	a.respondError(w, util.ErrNotImplemented("secondary indexes"))
}

func (a *API) dropIndex(w http.ResponseWriter, r *http.Request) {
	c, err := a.collection(r, r.PathValue("name"))
	if err != nil {
		a.respondError(w, err)
		return
	}
	if r.PathValue("field") == c.PrimaryField {
		a.respondError(w, util.ErrInvalidParameter("the primary index cannot be deleted"))
		return
	}
	a.respondError(w, util.ErrNotImplemented("secondary indexes"))
}

func collectionView(name, primaryField string, bucketCount uint32, recordCount uint64) collectionResponse {
	return collectionResponse{
		Name:         name,
		PrimaryField: primaryField,
		BucketCount:  bucketCount,
		RecordCount:  recordCount,
	}
}

func decodeJSON(r *http.Request, dst any) error {
	if r.Body == nil {
		return util.ErrInvalidJSON("the body is empty")
	}
	body, err := io.ReadAll(r.Body)
	if err != nil {
		return util.ErrInvalidJSON(err.Error())
	}
	if err := codec.Validate(body); err != nil {
		return err
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return util.ErrInvalidJSON(err.Error())
	}
	var trailing any
	if err := dec.Decode(&trailing); !errors.Is(err, io.EOF) {
		return util.ErrInvalidJSON("unexpected data after the JSON object")
	}
	return nil
}

func (a *API) collection(r *http.Request, name string) (collectionResponse, error) {
	var c collectionResponse
	err := a.db.View(r.Context(), func(v *engine.View) error {
		info, err := v.Collection(name)
		if err == nil {
			c = collectionView(info.Name, info.PrimaryField, info.BucketCount, info.RecordCount)
		}
		return err
	})
	return c, err
}

func (a *API) respondJSON(w http.ResponseWriter, status int, value any) {
	if err := writeJSON(w, status, value); err != nil {
		a.log.Error("write API response", "err", err)
	}
}
