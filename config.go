package core

import (
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app/internal/hooks"
	"github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app/observability"
	"github.com/GPA-Gruppo-Progetti-Avanzati-SRL/tpm-common/util"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/viper"
)

const (
	DateFormat         = "2006-01-02"
	DateTimeFormat     = "2006-01-02 15:04:05"
	DateTimeZoneFormat = "2006-01-02T15:04:05.999Z07:00"
)

type Config struct {
	Log struct {
		Ignore     bool
		Level      string
		EnableJSON bool
		Metric     bool
	}
	Metrics   hooks.MetricsConfig `yaml:"metrics" mapstructure:"metrics" json:"metrics"`
	AppConfig any                 `yaml:"config" mapstructure:"config" json:"config"`
}

func ReadConfig(projectConfigFile, ConfigFileEnvVar string, appconfig any) error {

	configPath := os.Getenv(ConfigFileEnvVar)
	var cfgFileReader *strings.Reader
	if configPath != "" {
		if _, err := os.Stat(configPath); err == nil {
			log.Info().Str("cfg-file-name", configPath).Msg("reading config")
			cfgContent, rerr := util.ReadFileAndResolveEnvVars(configPath)
			if rerr != nil {
				return rerr
			}
			cfgFileReader = strings.NewReader(string(cfgContent))

		} else {
			return fmt.Errorf("the %s env variable has been set but no file cannot be found at %s", ConfigFileEnvVar, configPath)
		}
	} else {
		log.Info().Msgf("The config path variable %s has not been set. Reverting to bundled configuration", ConfigFileEnvVar)
		cfgFileReader = strings.NewReader(util.ResolveConfigValueToString(projectConfigFile))

		// return nil, fmt.Errorf("the config path variable %s has not been set; please set", ConfigFileEnvVar)
	}

	var config = Config{
		AppConfig: appconfig,
	}

	// Un'istanza locale e non la viper globale del package: quella sopravvive alla chiamata, quindi
	// una seconda ReadConfig nello stesso processo (i test, un CLI che rilegge) ereditava chiavi e
	// default della prima, e qualunque altro codice che usasse la globale — il CLI coi suoi flag —
	// ci leggeva dentro la config dell'app. Breaking a runtime, senza errore di compilazione: un'app
	// che leggeva viper.Get* dopo l'avvio riceve ora i valori zero, e va migrata ai campi della
	// propria sezione `app:`.
	v := viper.New()
	v.SetConfigType("yaml")

	v.SetDefault("log.metric", true)

	// Default del server ops. Riproducono il comportamento storico: host vuoto significava
	// ":2112", cioè tutte le interfacce — necessario perché Prometheus scrapa l'IP del pod, non
	// 127.0.0.1. pprof resta spento salvo richiesta esplicita: la porta è raggiungibile da chi
	// arriva al processo, e /debug/pprof/profile è un CPU-burn mentre /heap può contenere segreti.
	v.SetDefault("metrics.host", "0.0.0.0")
	v.SetDefault("metrics.port", 2112)
	v.SetDefault("metrics.pprof", false)
	v.SetDefault("metrics.read-header-timeout", 5*time.Second)

	// Senza un default, un file che non nomina `log.level` arriva qui con la stringa vuota, che
	// zerolog.ParseLevel accetta come NoLevel: il livello globale finiva sopra Fatal, e ogni
	// log.Fatal successivo — MODE non ammesso, IValidate di Boot, quelli dell'app — usciva con
	// codice 1 senza stampare nulla.
	v.SetDefault("log.level", "info")

	if verr := v.ReadConfig(cfgFileReader); verr != nil {
		return fmt.Errorf("unable to read config: %w", verr)
	}
	if err := checkUnresolvedVars(v.AllSettings()); err != nil {
		return err
	}
	if err := v.Unmarshal(&config); err != nil {
		return fmt.Errorf("unable to decode config: %w", err)
	}

	// La sezione `metrics:` è consumata dalla libreria stessa (observability.NewServerMetrics), esattamente
	// come `log:` qui sotto: si deposita ora, mentre la struct è viva, perché ReadConfig la scarta.
	hooks.Metrics = config.Metrics

	if !config.Log.Ignore {
		lvl, err := parseLogLevel(config.Log.Level)
		if err != nil {
			return err
		}
		zerolog.SetGlobalLevel(lvl)
	}

	// Il logger si ricostruisce da zero in entrambi i rami: agganciare l'hook a quello corrente lo
	// accumulerebbe a ogni ReadConfig, e ogni evento verrebbe contato una volta per chiamata.
	zerolog.TimeFieldFormat = DateTimeZoneFormat
	if !config.Log.EnableJSON {
		output := zerolog.ConsoleWriter{
			Out:             os.Stdout,
			TimeFormat:      DateTimeZoneFormat,
			FormatFieldName: func(i any) string { return fmt.Sprintf("%s:", i) },
		}
		log.Logger = zerolog.New(output).With().Timestamp().Logger()
	} else {
		log.Logger = zerolog.New(os.Stderr).With().Timestamp().Logger()
	}

	if config.Log.Metric {
		log.Logger = log.Logger.Hook(observability.SharedMetricLogHook())
	}

	if errValidate := ValidateStruct(config); errValidate != nil {
		// NON si logga la config: a questo punto i ${...} sono già risolti, quindi il dump
		// conterrebbe password e DSN in chiaro. L'errore nomina già i campi invalidi, che è
		// l'unica cosa che serve per correggere il file.
		return fmt.Errorf("error validating config: %w", errValidate)
	}

	return nil
}

// checkUnresolvedVars ferma l'avvio se un valore della config contiene ancora un ${VAR}.
//
// La sostituzione di tpm-common (util.ResolveConfigValueTo*) rimpiazza solo le variabili definite
// e lascia il letterale delle altre: un `password: ${MONGODB_PWD_ENV}` senza la variabile diventava
// la password "${MONGODB_PWD_ENV}", e un `token: ${TRIGGER_TOKEN}` un token scritto nel repo. Il
// guasto si manifestava lontano dalla causa — un'autenticazione fallita al primo uso — o non si
// manifestava affatto.
//
// Il residuo si cerca con util.ConfigValueRegexp, la stessa regex con cui tpm-common sostituisce,
// così "non risolta" significa esattamente "che tpm-common non ha sostituito". Si guardano i valori
// già letti da viper e non il testo del file: un ${VAR} in un commento YAML non conta, e l'errore
// nomina la chiave. Il valore non si stampa (è il letterale della variabile, ma a fianco potrebbe
// esserci un segreto già risolto), solo chiave e variabile.
func checkUnresolvedVars(settings map[string]any) error {
	var found []string
	var walk func(path string, v any)
	walk = func(path string, v any) {
		switch t := v.(type) {
		case map[string]any:
			for k, sub := range t {
				walk(joinKey(path, k), sub)
			}
		case []any:
			for i, sub := range t {
				walk(fmt.Sprintf("%s[%d]", path, i), sub)
			}
		case string:
			for _, m := range util.ConfigValueRegexp.FindAllStringSubmatch(t, -1) {
				found = append(found, path+": "+m[2])
			}
		}
	}
	walk("", settings)
	if len(found) == 0 {
		return nil
	}
	slices.Sort(found)
	return fmt.Errorf("variabili d'ambiente non definite nella config (chiave: variabile): %s", strings.Join(found, ", "))
}

func joinKey(path, k string) string {
	if path == "" {
		return k
	}
	return path + "." + k
}

// parseLogLevel accetta sia il nome del livello ("debug", "INFO") sia il suo valore numerico
// zerolog ("-1".."7"). Rifiuta NoLevel e Disabled scritti per nome, perché nessuno dei due è un
// livello: il primo è ciò che ParseLevel ritorna per la stringa vuota, il secondo spegne anche i
// Fatal. Chi vuole davvero il silenzio ha `log.ignore`.
func parseLogLevel(s string) (zerolog.Level, error) {
	if i, err := strconv.Atoi(s); err == nil {
		return zerolog.Level(i), nil
	}
	lvl, err := zerolog.ParseLevel(strings.ToLower(strings.TrimSpace(s)))
	if err != nil {
		return zerolog.NoLevel, fmt.Errorf("log.level %q: %w", s, err)
	}
	if lvl == zerolog.NoLevel || lvl == zerolog.Disabled {
		return zerolog.NoLevel, fmt.Errorf("log.level %q is not a level (use trace, debug, info, warn, error, fatal, panic)", s)
	}
	return lvl, nil
}
