package inbound

import (
	"net/http"

	"github.com/COPUR/daily-ev-news-serverless-go/internal/catalog/application"
)

// HTTP responses are their own types, separate from the application's results
// and from the domain's aggregates. The wire shape is a contract with every
// client that has already been written against it, so it changes only
// deliberately — a field renamed in a use-case result must not silently rename
// itself in the API.

// importResponse is one import as the API states it. Reason is always present,
// empty until a rejection or a chunk failure records one; Live says whether
// this import is the catalogue's active version at the time of the answer.
type importResponse struct {
	ImportId     string `json:"importId"`
	Vendor       string `json:"vendor"`
	State        string `json:"state"`
	ChunkCount   uint32 `json:"chunkCount"`
	ChunksRead   int    `json:"chunksRead"`
	ProductCount int    `json:"productCount"`
	Reason       string `json:"reason"`
	Version      uint64 `json:"version"`
	Live         bool   `json:"live"`
}

type importListResponse struct {
	Items      []importResponse `json:"items"`
	NextCursor string           `json:"nextCursor,omitempty"`
}

// catalogStateResponse is where the catalogue is. ActiveImportId is empty for a
// catalogue nobody has activated.
type catalogStateResponse struct {
	ActiveImportId string `json:"activeImportId"`
	Activations    int    `json:"activations"`
	Version        uint64 `json:"version"`
}

// productResponse is one product as the live version states it. StatedBy is
// the import that said so: provenance travels with the answer.
type productResponse struct {
	ProductId string `json:"productId"`
	Sku       string `json:"sku"`
	Name      string `json:"name"`
	Vendor    string `json:"vendor"`
	Category  string `json:"category"`
	Warehouse string `json:"warehouse"`
	UnitCount uint32 `json:"unitCount"`
	StatedBy  string `json:"statedBy"`
}

type productListResponse struct {
	Items      []productResponse `json:"items"`
	NextCursor string            `json:"nextCursor,omitempty"`
}

// previewResponse is what a governed command will do and the phrase that
// confirms exactly that. The phrase is derived from the digest, so a client
// that stores one cannot replay it against a different change.
type previewResponse struct {
	Action        string `json:"action"`
	Summary       string `json:"summary"`
	AffectedCount int    `json:"affectedCount"`
	Digest        string `json:"digest"`
	Confirmation  string `json:"confirmation"`
}

// migrationResponse carries the preview and the import it concerns: the live
// version on a preview, the derived validated import once confirmed.
type migrationResponse struct {
	Preview previewResponse `json:"preview"`
	Import  importResponse  `json:"import"`
}

// rollbackResponse carries the preview and the catalogue's state: unchanged on
// a preview, pointing at the target once confirmed.
type rollbackResponse struct {
	Preview previewResponse      `json:"preview"`
	Catalog catalogStateResponse `json:"catalog"`
}

func toImportResponse(res application.ImportSummary) importResponse {
	return importResponse{
		ImportId:     res.ImportId,
		Vendor:       res.Vendor,
		State:        res.State,
		ChunkCount:   res.ChunkCount,
		ChunksRead:   res.ChunksRead,
		ProductCount: res.ProductCount,
		Reason:       res.Reason,
		Version:      res.Version,
		Live:         res.Live,
	}
}

func toImportListResponse(page application.ImportPage) importListResponse {
	out := importListResponse{Items: make([]importResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, toImportResponse(item))
	}
	return out
}

func toCatalogStateResponse(state application.CatalogState) catalogStateResponse {
	return catalogStateResponse{
		ActiveImportId: state.ActiveImportId,
		Activations:    state.Activations,
		Version:        state.Version,
	}
}

func toProductResponse(p application.ProductSummary) productResponse {
	return productResponse{
		ProductId: p.ProductId,
		Sku:       p.Sku,
		Name:      p.Name,
		Vendor:    p.Vendor,
		Category:  p.Category,
		Warehouse: p.Warehouse,
		UnitCount: p.UnitCount,
		StatedBy:  p.StatedBy,
	}
}

func toProductListResponse(page application.ProductPage) productListResponse {
	out := productListResponse{Items: make([]productResponse, 0, len(page.Items)), NextCursor: page.NextCursor}
	for _, item := range page.Items {
		out.Items = append(out.Items, toProductResponse(item))
	}
	return out
}

func toPreviewResponse(p application.Preview) previewResponse {
	return previewResponse{
		Action:        p.Action,
		Summary:       p.Summary,
		AffectedCount: p.AffectedCount,
		Digest:        p.Digest,
		Confirmation:  p.Confirmation,
	}
}

func toMigrationResponse(preview application.Preview, imp application.ImportSummary) migrationResponse {
	return migrationResponse{Preview: toPreviewResponse(preview), Import: toImportResponse(imp)}
}

func toRollbackResponse(preview application.Preview, state application.CatalogState) rollbackResponse {
	return rollbackResponse{Preview: toPreviewResponse(preview), Catalog: toCatalogStateResponse(state)}
}

// respondImport maps an import command's result, or the error that replaced it.
func (h *Handler) respondImport(w http.ResponseWriter, r *http.Request, status int, res application.ImportSummary, err error) {
	if err != nil {
		h.respond(w, r, status, nil, absentImport, err)
		return
	}
	h.write(w, r, status, toImportResponse(res))
}

// respondCatalogState maps a catalogue command's result, or the error that
// replaced it.
func (h *Handler) respondCatalogState(w http.ResponseWriter, r *http.Request, status int, state application.CatalogState, err error) {
	if err != nil {
		h.respond(w, r, status, nil, absentImport, err)
		return
	}
	h.write(w, r, status, toCatalogStateResponse(state))
}
