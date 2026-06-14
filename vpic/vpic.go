// Package vpic is the library behind the vpic command line:
// the HTTP client, request shaping, and the typed data models for the NHTSA
// Vehicle Product Information Catalog (VPIC) API.
//
// The Client here is the spine every command shares. It sets a real
// User-Agent, paces requests so a busy session stays polite, and retries the
// transient failures (429 and 5xx) that any public API throws under load.
// Build your endpoint calls and JSON decoding on top of it.
package vpic

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// DefaultUserAgent identifies the client to VPIC.
const DefaultUserAgent = "vpic-cli/dev (+https://github.com/tamnd/vpic-cli)"

// Host is the NHTSA VPIC API host.
const Host = "vpic.nhtsa.dot.gov"

// BaseURL is the root every request is built from.
const BaseURL = "https://" + Host

// Make is a vehicle manufacturer.
type Make struct {
	ID   int    `kit:"id" json:"make_id"`
	Name string `json:"make_name"`
}

// Model is a vehicle model for a given make and year.
type Model struct {
	MakeID   int    `json:"make_id"`
	MakeName string `json:"make_name"`
	ModelID  int    `kit:"id" json:"model_id"`
	Name     string `json:"model_name"`
}

// VINDecode holds the decoded fields from a VIN lookup.
type VINDecode struct {
	VIN             string `kit:"id" json:"vin"`
	Make            string `json:"make"`
	Model           string `json:"model"`
	ModelYear       string `json:"model_year"`
	BodyClass       string `json:"body_class"`
	VehicleType     string `json:"vehicle_type"`
	DriveType       string `json:"drive_type"`
	FuelTypePrimary string `json:"fuel_type_primary"`
	EngineHP        string `json:"engine_hp"`
	EngineModel     string `json:"engine_model"`
	Displacement    string `json:"displacement_l"`
	PlantCity       string `json:"plant_city"`
	PlantCountry    string `json:"plant_country"`
}

// VehicleType is a vehicle type for a given make.
type VehicleType struct {
	ID   int    `kit:"id" json:"type_id"`
	Name string `json:"type_name"`
}

// wire types

type wireResponse struct {
	Count   int               `json:"Count"`
	Message string            `json:"Message"`
	Results []json.RawMessage `json:"Results"`
}

type wireMake struct {
	MakeID   int    `json:"Make_ID"`
	MakeName string `json:"Make_Name"`
}

type wireModel struct {
	MakeID    int    `json:"Make_ID"`
	MakeName  string `json:"Make_Name"`
	ModelID   int    `json:"Model_ID"`
	ModelName string `json:"Model_Name"`
}

type wireVINResult struct {
	ABS             string `json:"ABS"`
	BodyClass       string `json:"BodyClass"`
	Make            string `json:"Make"`
	Model           string `json:"Model"`
	ModelYear       string `json:"ModelYear"`
	PlantCity       string `json:"PlantCity"`
	PlantCountry    string `json:"PlantCountry"`
	VehicleType     string `json:"VehicleType"`
	DriveType       string `json:"DriveType"`
	FuelTypePrimary string `json:"FuelTypePrimary"`
	EngineHP        string `json:"EngineHP"`
	EngineModel     string `json:"EngineModel"`
	DisplacementL   string `json:"DisplacementL"`
	ErrorCode       string `json:"ErrorCode"`
}

type wireVehicleType struct {
	VehicleTypeId   int    `json:"VehicleTypeId"`
	VehicleTypeName string `json:"VehicleTypeName"`
}

// Client talks to the NHTSA VPIC API over HTTP.
type Client struct {
	HTTP      *http.Client
	UserAgent string
	// Rate is the minimum gap between requests. Zero means no pacing.
	Rate    time.Duration
	Retries int

	last time.Time
}

// NewClient returns a Client with sensible defaults: a 30s timeout, a 300ms
// minimum gap between requests, and five retries on transient errors.
func NewClient() *Client {
	return &Client{
		HTTP:      &http.Client{Timeout: 30 * time.Second},
		UserAgent: DefaultUserAgent,
		Rate:      300 * time.Millisecond,
		Retries:   5,
	}
}

// get fetches url and returns the response body. It paces and retries according
// to the client's settings. The caller owns nothing extra; the body is read
// fully and closed here.
func (c *Client) get(ctx context.Context, url string) ([]byte, error) {
	var lastErr error
	for attempt := 0; attempt <= c.Retries; attempt++ {
		if attempt > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(backoff(attempt)):
			}
		}
		body, retry, err := c.do(ctx, url)
		if err == nil {
			return body, nil
		}
		lastErr = err
		if !retry {
			return nil, err
		}
	}
	return nil, fmt.Errorf("get %s: %w", url, lastErr)
}

func (c *Client) do(ctx context.Context, url string) (body []byte, retry bool, err error) {
	c.pace()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, false, err
	}
	req.Header.Set("User-Agent", c.UserAgent)

	resp, err := c.HTTP.Do(req)
	if err != nil {
		return nil, true, err
	}
	defer func() { _ = resp.Body.Close() }()

	if resp.StatusCode == http.StatusTooManyRequests || resp.StatusCode >= 500 {
		return nil, true, fmt.Errorf("http %d", resp.StatusCode)
	}
	if resp.StatusCode != http.StatusOK {
		return nil, false, fmt.Errorf("http %d", resp.StatusCode)
	}

	b, err := io.ReadAll(resp.Body)
	if err != nil {
		return nil, true, err
	}
	return b, false, nil
}

// pace blocks until at least Rate has passed since the previous request.
func (c *Client) pace() {
	if c.Rate <= 0 {
		return
	}
	if wait := c.Rate - time.Since(c.last); wait > 0 {
		time.Sleep(wait)
	}
	c.last = time.Now()
}

func backoff(attempt int) time.Duration {
	d := time.Duration(attempt) * 500 * time.Millisecond
	if d > 5*time.Second {
		d = 5 * time.Second
	}
	return d
}

// getResults fetches url and decodes the Results array from the wire response.
func (c *Client) getResults(ctx context.Context, url string) ([]json.RawMessage, error) {
	body, err := c.get(ctx, url)
	if err != nil {
		return nil, err
	}
	var resp wireResponse
	if err := json.Unmarshal(body, &resp); err != nil {
		return nil, err
	}
	return resp.Results, nil
}

// ListMakes returns all vehicle makes, truncated to limit (0 = no limit).
func (c *Client) ListMakes(ctx context.Context, limit int) ([]Make, error) {
	results, err := c.getResults(ctx, BaseURL+"/api/vehicles/GetAllMakes?format=json")
	if err != nil {
		return nil, err
	}
	var out []Make
	for _, raw := range results {
		var w wireMake
		if err := json.Unmarshal(raw, &w); err != nil {
			continue
		}
		out = append(out, Make{ID: w.MakeID, Name: w.MakeName})
		if limit > 0 && len(out) >= limit {
			break
		}
	}
	return out, nil
}

// GetModels returns models for a given make and model year.
func (c *Client) GetModels(ctx context.Context, make string, year int) ([]Model, error) {
	url := fmt.Sprintf("%s/api/vehicles/GetModelsForMakeYear/make/%s/modelyear/%d?format=json",
		BaseURL, make, year)
	results, err := c.getResults(ctx, url)
	if err != nil {
		return nil, err
	}
	var out []Model
	for _, raw := range results {
		var w wireModel
		if err := json.Unmarshal(raw, &w); err != nil {
			continue
		}
		out = append(out, Model{
			MakeID:   w.MakeID,
			MakeName: w.MakeName,
			ModelID:  w.ModelID,
			Name:     w.ModelName,
		})
	}
	return out, nil
}

// DecodeVIN decodes a VIN number and returns the key fields.
// ErrorCode "0" = success, "6" = invalid VIN, "8" = check-digit mismatch (usable),
// "11" = incomplete VIN (returns error).
func (c *Client) DecodeVIN(ctx context.Context, vin string) (*VINDecode, error) {
	url := fmt.Sprintf("%s/api/vehicles/DecodeVinValues/%s?format=json", BaseURL, vin)
	results, err := c.getResults(ctx, url)
	if err != nil {
		return nil, err
	}
	if len(results) == 0 {
		return nil, fmt.Errorf("no results for VIN %s", vin)
	}
	var w wireVINResult
	if err := json.Unmarshal(results[0], &w); err != nil {
		return nil, err
	}
	// Check for fatal error codes
	if strings.HasPrefix(w.ErrorCode, "11") {
		return nil, fmt.Errorf("incomplete VIN %s", vin)
	}
	return &VINDecode{
		VIN:             vin,
		Make:            w.Make,
		Model:           w.Model,
		ModelYear:       w.ModelYear,
		BodyClass:       w.BodyClass,
		VehicleType:     w.VehicleType,
		DriveType:       w.DriveType,
		FuelTypePrimary: w.FuelTypePrimary,
		EngineHP:        w.EngineHP,
		EngineModel:     w.EngineModel,
		Displacement:    w.DisplacementL,
		PlantCity:       w.PlantCity,
		PlantCountry:    w.PlantCountry,
	}, nil
}

// GetVehicleTypes returns vehicle types for a given make.
func (c *Client) GetVehicleTypes(ctx context.Context, make string) ([]VehicleType, error) {
	url := fmt.Sprintf("%s/api/vehicles/GetVehicleTypesForMake/%s?format=json", BaseURL, make)
	results, err := c.getResults(ctx, url)
	if err != nil {
		return nil, err
	}
	var out []VehicleType
	for _, raw := range results {
		var w wireVehicleType
		if err := json.Unmarshal(raw, &w); err != nil {
			continue
		}
		out = append(out, VehicleType{ID: w.VehicleTypeId, Name: w.VehicleTypeName})
	}
	return out, nil
}
