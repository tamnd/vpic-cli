package vpic

import (
	"context"
	"regexp"
	"strings"

	"github.com/tamnd/any-cli/kit"
	"github.com/tamnd/any-cli/kit/errs"
)

// domain.go exposes the NHTSA VPIC API as a kit Domain: a driver that a
// multi-domain host (ant) enables with a single blank import,
//
//	import _ "github.com/tamnd/vpic-cli/vpic"
//
// exactly as a database/sql program enables a driver with `import _
// "github.com/lib/pq"`. The init below registers it; the host then
// dereferences vpic:// URIs by routing to the operations Register installs.
// The same Domain also builds the standalone vpic binary (see cli.NewApp),
// so the binary and a host share one source of truth.
func init() { kit.Register(Domain{}) }

// Domain is the VPIC driver. It carries no state; the per-run client is
// built by the factory Register hands kit.
type Domain struct{}

// Info describes the scheme, the hostnames a pasted link is matched against,
// and the identity reused for the binary's help and version.
func (Domain) Info() kit.DomainInfo {
	return kit.DomainInfo{
		Scheme: "vpic",
		Hosts:  []string{Host},
		Identity: kit.Identity{
			Binary: "vpic",
			Short:  "Decode VINs and explore vehicle data from NHTSA VPIC",
			Long: `A command line for the NHTSA Vehicle Product Information Catalog (VPIC) API.

vpic reads public NHTSA VPIC data over plain HTTPS, shapes it into clean
records, and prints output that pipes into the rest of your tools. No API
key, nothing to run alongside it.`,
			Site: Host,
			Repo: "https://github.com/tamnd/vpic-cli",
		},
	}
}

// Register installs the client factory and every operation onto app.
func (Domain) Register(app *kit.App) {
	app.SetClient(newClient)

	kit.Handle(app, kit.OpMeta{Name: "makes", Group: "read", List: true,
		Summary: "List all vehicle makes"}, listMakes)

	kit.Handle(app, kit.OpMeta{Name: "models", Group: "read", List: true,
		Summary: "List models for a make and year",
		Args: []kit.Arg{
			{Name: "make", Help: "make name (e.g. ford, toyota)"},
			{Name: "year", Help: "model year (e.g. 2020)"},
		}}, getModels)

	kit.Handle(app, kit.OpMeta{Name: "vin", Group: "read", Single: true,
		Summary: "Decode a VIN number", URIType: "vin", Resolver: true,
		Args: []kit.Arg{{Name: "vin", Help: "17-digit VIN number"}}}, decodeVIN)

	kit.Handle(app, kit.OpMeta{Name: "types", Group: "read", List: true,
		Summary: "List vehicle types for a make",
		Args:    []kit.Arg{{Name: "make", Help: "make name (e.g. ford, honda)"}}}, getTypes)
}

// newClient builds the client from the host-resolved config.
func newClient(_ context.Context, cfg kit.Config) (any, error) {
	c := NewClient()
	if cfg.UserAgent != "" {
		c.UserAgent = cfg.UserAgent
	}
	if cfg.Rate > 0 {
		c.Rate = cfg.Rate
	}
	if cfg.Retries > 0 {
		c.Retries = cfg.Retries
	}
	if cfg.Timeout > 0 {
		c.HTTP.Timeout = cfg.Timeout
	}
	return c, nil
}

// --- inputs ---

type makesInput struct {
	Limit  int     `kit:"flag,inherit" help:"max makes" default:"20"`
	Client *Client `kit:"inject"`
}

type modelsInput struct {
	Make   string  `kit:"arg" help:"make name (e.g. ford, toyota)"`
	Year   int     `kit:"arg" help:"model year (e.g. 2020)"`
	Client *Client `kit:"inject"`
}

type vinInput struct {
	VIN    string  `kit:"arg" help:"17-digit VIN number"`
	Client *Client `kit:"inject"`
}

type typesInput struct {
	Make   string  `kit:"arg" help:"make name (e.g. ford, honda)"`
	Client *Client `kit:"inject"`
}

// --- handlers ---

func listMakes(ctx context.Context, in makesInput, emit func(Make) error) error {
	makes, err := in.Client.ListMakes(ctx, in.Limit)
	if err != nil {
		return err
	}
	for _, m := range makes {
		if err := emit(m); err != nil {
			return err
		}
	}
	return nil
}

func getModels(ctx context.Context, in modelsInput, emit func(Model) error) error {
	models, err := in.Client.GetModels(ctx, in.Make, in.Year)
	if err != nil {
		return err
	}
	for _, m := range models {
		if err := emit(m); err != nil {
			return err
		}
	}
	return nil
}

func decodeVIN(ctx context.Context, in vinInput, emit func(*VINDecode) error) error {
	v, err := in.Client.DecodeVIN(ctx, in.VIN)
	if err != nil {
		return err
	}
	return emit(v)
}

func getTypes(ctx context.Context, in typesInput, emit func(VehicleType) error) error {
	types, err := in.Client.GetVehicleTypes(ctx, in.Make)
	if err != nil {
		return err
	}
	for _, t := range types {
		if err := emit(t); err != nil {
			return err
		}
	}
	return nil
}

// vinRE matches a valid 17-character VIN (no I, O, Q).
var vinRE = regexp.MustCompile(`^[A-HJ-NPR-Z0-9]{17}$`)

// Classify turns any accepted input into the canonical (type, id).
func (Domain) Classify(input string) (uriType, id string, err error) {
	input = strings.TrimSpace(input)
	upper := strings.ToUpper(input)
	if vinRE.MatchString(upper) {
		return "vin", upper, nil
	}
	// looks like a make name: letters/spaces/hyphens
	if regexp.MustCompile(`^[A-Za-z][A-Za-z0-9 \-]*$`).MatchString(input) {
		return "make", strings.ToLower(input), nil
	}
	return "query", input, nil
}

// Locate is the inverse: the live https URL for a (type, id).
func (Domain) Locate(uriType, id string) (string, error) {
	switch uriType {
	case "vin":
		return "https://" + Host + "/decoder/vehicle/index/" + id, nil
	case "make":
		return BaseURL + "/api/vehicles/GetAllMakes?format=json", nil
	default:
		return "", errs.Usage("vpic has no resource type %q", uriType)
	}
}

// mapErr converts a library error into the kit error kind.
func mapErr(err error) error {
	return err
}
