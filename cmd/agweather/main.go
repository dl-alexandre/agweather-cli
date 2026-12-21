// Command agweather reports daily agricultural weather by location.
package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
	"strings"
	"text/tabwriter"
	"time"

	"github.com/alecthomas/kong"
	"github.com/dl-alexandre/agweather-go"
	"github.com/dl-alexandre/cli-tools/command"
	"github.com/dl-alexandre/cli-tools/version"
)

type period struct {
	Location string `required:"" help:"Site name from stations list."`
	Start    string `help:"First date (YYYY-MM-DD) instead of --days."`
	End      string `help:"Inclusive last date, defaults to yesterday in fixed PST."`
	Days     *int   `help:"Number of days ending on --end (default 7, maximum 366)."`
	Save     string `help:"Save a new JSON snapshot for offline use."`
}

type cli struct {
	Format   string   `enum:"table,json" default:"table" help:"Output format, table or json."`
	Catalog  string   `help:"Use a custom JSON site catalog."`
	Version  struct{} `cmd:"" help:"Show version."`
	Stations struct {
		List   struct{} `cmd:"" help:"List configured sites and station pairings."`
		Nearby struct {
			Lat float64 `required:"" help:"Latitude in decimal degrees."`
			Lon float64 `required:"" help:"Longitude in decimal degrees."`
		} `cmd:"" help:"Rank catalog stations by distance in miles."`
	} `cmd:"" help:"Explore configured weather stations."`
	Rainfall   period `cmd:"" help:"Daily precipitation from CIMIS and CDEC."`
	Eto        period `cmd:"" help:"Reference evapotranspiration from CIMIS and Spatial CIMIS."`
	Irrigation struct {
		period
		KC        float64 `name:"kc" required:"" help:"Crop coefficient."`
		Effective float64 `name:"effective-rainfall-mm" required:"" help:"Effective rainfall over this period in mm."`
	} `cmd:"" help:"Estimate net irrigation from complete daily reference ET."`
	Compare struct {
		period
		Metric string `enum:"precipitation,eto" default:"precipitation" help:"Metric to compare."`
	} `cmd:"" help:"Compare providers, including NOAA daily reports for rain."`
	Show struct {
		File string `arg:"" type:"existingfile" help:"Saved JSON snapshot."`
	} `cmd:"" help:"Read a saved report offline, including all source values."`
}

// Kong otherwise treats a separate negative longitude as a short flag.
func coordinateArgs(args []string) []string {
	out := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			return append(out, args[i:]...)
		}
		if (arg == "--lat" || arg == "--lon") && i+1 < len(args) && strings.HasPrefix(args[i+1], "-") {
			if _, err := strconv.ParseFloat(args[i+1], 64); err == nil {
				i++
				arg += "=" + args[i]
			}
		}
		out = append(out, arg)
	}
	return out
}

func main() {
	os.Args = coordinateArgs(os.Args)
	config := command.Config{Name: "agweather", Version: version.Version, Repository: "dl-alexandre/agweather-cli", Model: func() any { return &cli{} }, Credentials: [][]string{{"CIMIS_APP_KEY"}}}
	config.Start()
	var flags cli
	ctx := command.Parse(&flags, kong.Name(config.Name), kong.Description("Agricultural weather by location. Rainfall works without an API key."))
	if err := flags.run(ctx.Selected().Path(), time.Now(), weather.NewSources(os.Getenv("CIMIS_APP_KEY")), os.Stdout, os.Stderr); err != nil {
		command.Report(err, flags.Format == "json")
		os.Exit(1)
	}
}

func (p period) dates(now time.Time) (time.Time, time.Time, error) {
	yesterday := now.In(time.FixedZone("PST", -8*3600)).AddDate(0, 0, -1)
	end, err := time.Parse(time.DateOnly, yesterday.Format(time.DateOnly))
	if p.End != "" {
		end, err = time.Parse(time.DateOnly, p.End)
	}
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid end: %w", err)
	}
	days := 7
	if p.Days != nil {
		if p.Start != "" || *p.Days < 1 || *p.Days > 366 {
			return time.Time{}, time.Time{}, errors.New("use --days 1..366 or --start")
		}
		days = *p.Days
	}
	start := end.AddDate(0, 0, 1-days)
	if p.Start != "" {
		start, err = time.Parse(time.DateOnly, p.Start)
	}
	if err != nil {
		return time.Time{}, time.Time{}, fmt.Errorf("invalid start: %w", err)
	}
	return start, end, nil
}

func (c cli) run(cmd string, now time.Time, sources weather.Sources, out, diag io.Writer) error {
	if cmd == "version" {
		_, err := fmt.Fprintln(out, "agweather", version.Version)
		return err
	}
	if cmd == "show" {
		var report weather.Report
		data, err := os.ReadFile(c.Show.File)
		if err != nil {
			return err
		}
		if err := json.Unmarshal(data, &report); err != nil {
			return err
		}
		if len(report.Days) == 0 || report.Site.Name == "" {
			return errors.New("expected an agweather snapshot")
		}
		report.ScreenRain()
		return printReport(out, diag, report, true, c.Format)
	}
	catalog := weather.DefaultCatalog()
	if c.Catalog != "" {
		f, err := os.Open(c.Catalog)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		catalog, err = weather.ReadCatalog(f)
		if err != nil {
			return fmt.Errorf("catalog: %w", err)
		}
	}
	var p period
	var metric string
	switch cmd {
	case "stations list":
		if c.Format == "json" {
			return json.NewEncoder(out).Encode(catalog)
		}
		t := table(out)
		if _, err := fmt.Fprintln(t, "LOCATION\tPROVIDER\tSTATION\tNAME"); err != nil {
			return err
		}
		for _, site := range catalog {
			for _, st := range site.Stations {
				if _, err := fmt.Fprintf(t, "%s\t%s\t%s\t%s\n", site.Name, st.Provider, st.ID, st.Name); err != nil {
					return err
				}
			}
		}
		return t.Flush()
	case "stations nearby":
		point := c.Stations.Nearby
		if !weather.ValidPoint(point.Lat, point.Lon) {
			return errors.New("invalid latitude or longitude")
		}
		matches := catalog.Nearby(point.Lat, point.Lon)
		if c.Format == "json" {
			return json.NewEncoder(out).Encode(matches)
		}
		t := table(out)
		if _, err := fmt.Fprintln(t, "MILES\tPROVIDER\tSTATION\tNAME"); err != nil {
			return err
		}
		for _, st := range matches {
			if _, err := fmt.Fprintf(t, "%.2f\t%s\t%s\t%s\n", st.Miles, st.Provider, st.ID, st.Name); err != nil {
				return err
			}
		}
		return t.Flush()
	case "rainfall":
		p, metric = c.Rainfall, weather.Precipitation
	case "eto":
		p, metric = c.Eto, weather.ReferenceET
	case "irrigation":
		p, metric = c.Irrigation.period, weather.ReferenceET
		if _, err := weather.CalculateIrrigation(0, c.Irrigation.KC, c.Irrigation.Effective); err != nil {
			return err
		}
	case "compare":
		p, metric = c.Compare.period, c.Compare.Metric
	default:
		return fmt.Errorf("unknown command %q", cmd)
	}
	site, err := catalog.Lookup(p.Location)
	if err != nil {
		return err
	}
	start, end, err := p.dates(now)
	if err != nil {
		return err
	}
	report, err := sources.Daily(site, metric, start, end, cmd == "compare")
	if err != nil {
		return err
	}
	if cmd == "irrigation" {
		if report.TotalMM == nil {
			return fmt.Errorf("irrigation requires complete reference ET (%d/%d days covered)", report.Covered, len(report.Days))
		}
		estimate, err := weather.CalculateIrrigation(*report.TotalMM, c.Irrigation.KC, c.Irrigation.Effective)
		if err != nil {
			return err
		}
		report.Irrigation = &estimate
	}
	if p.Save != "" {
		f, err := os.OpenFile(p.Save, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
		if err != nil {
			return err
		}
		if err := errors.Join(json.NewEncoder(f).Encode(report), f.Close()); err != nil {
			_ = os.Remove(p.Save)
			return err
		}
	}
	return printReport(out, diag, report, cmd == "compare", c.Format)
}

func table(w io.Writer) *tabwriter.Writer { return tabwriter.NewWriter(w, 0, 4, 2, ' ', 0) }

func amount(v *float64) string {
	if v == nil {
		return "—"
	}
	return strconv.FormatFloat(*v, 'f', -1, 64)
}

func printReport(out, diag io.Writer, r weather.Report, compare bool, format string) error {
	if format == "json" {
		return json.NewEncoder(out).Encode(r)
	}
	for _, warning := range r.Warnings {
		if _, err := fmt.Fprintln(diag, "Warning:", warning); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintf(out, "%s · %s (mm) · %d/%d days covered\n", r.Site.Name, r.Metric, r.Covered, len(r.Days)); err != nil {
		return err
	}
	anomalies := 0
	for _, d := range r.Days {
		if d.Anomaly != "" {
			anomalies++
		}
	}
	t := table(out)
	if _, err := fmt.Fprint(t, "DATE\tMM\tSOURCE"); err != nil {
		return err
	}
	if anomalies > 0 {
		if _, err := fmt.Fprint(t, "\tREVIEW"); err != nil {
			return err
		}
	}
	if compare {
		if _, err := fmt.Fprint(t, "\tOBSERVATIONS (mm)"); err != nil {
			return err
		}
	}
	if _, err := fmt.Fprintln(t); err != nil {
		return err
	}
	hasNOAA := false
	for _, day := range r.Days {
		mm, source := "—", "unknown"
		if o := day.Selected; o != nil {
			mm, source = amount(o.MM), o.Station.Provider+" "+o.Station.ID
			if o.QC != "" {
				source += " [" + o.QC + "]"
			}
		}
		if _, err := fmt.Fprintf(t, "%s\t%s\t%s", day.Date, mm, source); err != nil {
			return err
		}
		if anomalies > 0 {
			if _, err := fmt.Fprint(t, "\t", day.Anomaly); err != nil {
				return err
			}
		}
		if compare {
			var cells []string
			for _, o := range day.Observations {
				cell := o.Station.Provider + " " + o.Station.ID + " " + amount(o.MM)
				if o.QC != "" {
					cell += " [" + o.QC + "]"
				}
				if o.Station.Provider == weather.NOAA {
					hasNOAA = true
				}
				cells = append(cells, cell)
			}
			if _, err := fmt.Fprint(t, "\t", strings.Join(cells, "   ")); err != nil {
				return err
			}
		}
		if _, err := fmt.Fprintln(t); err != nil {
			return err
		}
	}
	if err := t.Flush(); err != nil {
		return err
	}
	if anomalies > 0 {
		if _, err := fmt.Fprintf(out, "Rainfall review flags: %d. Dry NOAA windows exclude the fallback. Unverified amounts are included.\n", anomalies); err != nil {
			return err
		}
	}
	if hasNOAA {
		if _, err := fmt.Fprintln(out, "NOAA observation days can differ. NOAA never supplies the selected amount."); err != nil {
			return err
		}
	}
	if r.TotalMM == nil {
		_, err := fmt.Fprintln(out, "Period total unavailable due to gaps.")
		return err
	}
	if i := r.Irrigation; i != nil {
		_, err := fmt.Fprintf(out, "Reference ET %.3f mm · crop ET %.3f mm · effective rain %.3f mm · net irrigation %.3f mm\n", *r.TotalMM, i.CropETMM, i.EffectiveRainfallMM, i.NetNeedMM)
		return err
	}
	_, err := fmt.Fprintln(out, "Period total", amount(r.TotalMM), "mm")
	return err
}
