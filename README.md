# GO-CORE-APP

## Installation

    go get github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app

---

Libreria base delle applicazioni GPA (package radice `core` più un package per dominio, vedi *Struttura del modulo*): boot, configurazione YAML, error handling,
dependency injection su [uber/fx](https://uber-go.github.io/fx/), logging zerolog, validazione,
metriche OpenTelemetry/Prometheus, tracing, CLI cobra, HTTP client strumentato.

È la dipendenza comune di tutti gli altri moduli go-core: `go-core-api`, `go-core-mongo`,
`go-core-sql`, `go-core-redis`, `go-core-batch`, `go-core-kafka`.

**Richiede Go 1.27+.**

---

## Struttura del modulo

Dal 2026-09-30 il modulo non è più un unico package piatto: la radice `core` tiene il **runtime
dell'app** — boot, config, registry fx, errori, validazione — e il resto sta in un package per
dominio. I simboli **non hanno cambiato nome**, solo qualificatore (`core.Properties` →
`properties.Properties`), con una sola eccezione: **`core.ApplicationError` si chiama `core.Error`**.

| Import (`go-core-app/...`) | Package | Contenuto |
|---|---|---|
| *(radice)* | `core` | `Boot`/`App`, `Run`/`Start`, `WithTracing`/`WithServerMetrics`, `ReadConfig`/`Config`, `Mode`/`IsMode`, registry fx (`Provide*`, `Supply`, `Invoke`, `Populate`, `Module`, `ModuleClosed`, `Private`, `ProvideStruct`, `In`/`Out`), identità (`AppName`, `Logo`, `BuildVersion`, `SHA`, `BuildDate`), `WaitContext`, **errori** (`Error`, `TechnicalError`/`BusinessError`/`NotFoundError`, `AmbitErrors`, `Field`/`F`, `Ambit`), **validazione** (`ValidateStruct`, `IValidate`, `Validator`, `Translator`, `ErrValidation`), `FormatBytes`, `DateFormat`/`DateTimeFormat`/`DateTimeZoneFormat` |
| `properties` | `properties` | `Properties`, `BindProps`, `Inherit`, `IsZeroStruct`, i tag `PropTag`/`DefaultTag`/`ValidateTag` |
| `observability` | `observability` | server ops (`NewServerMetrics`, `MetricsConfig`, `MetricsSettings`, `DefaultMetricsHost`/`DefaultMetricsPort`/`DefaultMetricsReadHeaderTimeout`), `NewTracer`/`Tracer`, `MetricLogHook`/`SharedMetricLogHook`, `SlogHandler`, `ProfilingHandler`, `HealthHandler`, GOMEMLIMIT dal cgroup |
| `httpx` | `httpx` | `GenerateHttpClientWithInstrumentation`, `AddEndpointNameMetrics`, `DefaultHttpClientTimeout`, `ServeOnLifecycle` |
| `cli` | `cli` | `Execute`, `Exec`, `ITaskRunner`, `Task`, `TaskConfig`, `FlagDefinition` — l'unico che porta cobra |
| `utils` | `utils` | `Encrypt`/`Decrypt`, i date helper e `ErrDateParse`, `ConcurrentTwo`/`ConcurrentN`/`ErrConcurrentPanic`, `TaggedFields`, `GetHostname`/`UnknownHostname` |
| `page` | `page` | paginazione e sort (invariato) |

**Grafo degli import.** La radice importa `properties` e `observability`; loro non importano la
radice. `utils`, `page` e `cli` importano la radice (ritornano un `*core.Error`), e la radice non
importa loro. I due package che la radice importa e che hanno bisogno di qualcosa che vive qui lo
ricevono da `internal/hooks`, che l'`init()` di `core.go` riempie (internal: un'app non può sostituirli): `observability` l'identità dell'app
(`service.name`/`service.version`), `properties` il `Validator` — così una `RegisterValidation`
fatta dall'app su `core.Validator` vale anche per i tag `validate:` dei campi `prop:`. I `-X`
ldflags restano su `go-core-app.BuildVersion`/`SHA`/`BuildDate`.

**Migrazione.** `cmd/migrate-split` riscrive un'app secondo la tabella qui sopra: lavora sull'AST,
quindi tocca solo i riferimenti qualificati dall'import di go-core-app (con qualunque alias) e non
commenti, stringhe, campi omonimi o file generati. Aggiunge gli import dei subpackage, toglie quello
della radice se non serve più e formatta il file. Se un nome locale coincide con un package nuovo
(`properties`, `utils`) l'import prende un alias (`coreproperties`, `coreutils`); un dot-import di
go-core-app viene elencato e lasciato a mano (uscita 1).

```bash
go run github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app/cmd/migrate-split@latest .   # dalla root dell'app
go build ./...
```
---

## Boot dell'app

`core.Boot[A, S](core.App{...}) *S` è il preambolo di ogni app: identità, build info, lettura e
validazione della config (che configura anche il logging), fail-fast su `MODE` non ammesso, e il
`core.Supply` della sezione applicativa `*A`. Ritorna la sola sezione `services`, quella che si
spacchetta nei `*.Module`.

Il boot sta in **due file**: `main.go` (composition root) e `services/config.go` (soli Config).

```go
// main.go
func main() {
    svc := core.Boot[app.Config, services.Config](core.App{
        Name:         app.AppName,
        Logo:         appLogo,      // //go:embed app-logo.txt
        ConfigFile:   configFile,   // //go:embed config.yml
        ConfigEnvVar: "APP_CONFIG_FILE_PATH",
        Modes:        []string{engine.Api, engine.Worker}, // vuoto = app single-mode
    })

    coremongo.Module(&svc.Mongo)
    coreapi.Module(&svc.Api, coreapi.WithRoutes(routes.Register))

    core.Run(core.WithTracing())
}
```

```go
// services/config.go — SOLO i Config dei servizi, nessun wiring.
type Config struct {
    Mongo coremongo.Config `yaml:"mongo" mapstructure:"mongo"`
    Api   coreapi.Config   `yaml:"api"   mapstructure:"api"`
}
```

I type param di `Boot` sono **posizionali**: prima la config applicativa, poi quella dei servizi.
Invertirli non compila appena si usa il valore di ritorno. Su misconfig `Boot` fa `log.Fatal`:
l'app non parte, invece di girare con default silenziosi.

`core.Run(opts ...RunOption)` chiude il `main`. Le RunOption sostituiscono gli `Invoke` a mano:

| RunOption | Effetto |
|---|---|
| `core.WithTracing(modes...)` | esportazione OTLP delle trace |
| `core.WithServerMetrics(modes...)` | server ops su `0.0.0.0:2112` (`/metrics`, `/health`; `/debug/pprof/*` solo con `metrics.pprof: true`) |

> `WithServerMetrics` **non** va usata in mode API: `go-core-api` serve già `/metrics` sulla porta dell'API.

**Niente `app-config.go`, niente `init()` di boot, niente `version.go`.** Regola: `init()` solo per
l'auto-registrazione dei layer che non leggono la config (`core.ProvideAs[IData](NewData)`); tutto
ciò che consuma la config va in `main()`, dove l'ordine config → wiring → run si legge invece di
dipendere dall'ordine di init dei package.

---

## Configurazione

`core.ReadConfig(embeddedYAML, envVarName, target)` carica lo YAML via Viper con sostituzione delle
variabili d'ambiente (`${ENV_VAR}`), configura il logging e valida la struct (tag `validate:`).
Normalmente non si chiama a mano: lo fa `Boot`. Ogni guasto — file illeggibile, YAML non decodificabile,
`log.level` non valido, validazione — è **restituito** come `error` (è `Boot` a fare il `log.Fatal`).
`log.level` assente vale `info`: prima la stringa vuota diventava `NoLevel`, cioè un livello sopra
Fatal, e ogni `log.Fatal` successivo usciva senza stampare nulla.

**Una `${VAR}` non definita ferma l'avvio.** La sostituzione di tpm-common rimpiazza solo le
variabili che esistono e lascia il letterale delle altre: senza `MONGODB_PWD_ENV` la password
diventava la stringa `${MONGODB_PWD_ENV}`, e il guasto arrivava come un'autenticazione fallita al
primo uso (o, per un token, non arrivava affatto). Ora `ReadConfig` cerca i residui con
`util.ConfigValueRegexp` — la regex con cui tpm-common sostituisce — sui **valori** letti da viper
(un `${VAR}` in un commento YAML non conta) e ritorna un errore che elenca `chiave: VARIABILE`
(`config.services.mongo.password: MONGODB_PWD_ENV`), senza stampare valori. Non c'è una sintassi per
le variabili facoltative: in locale la variabile si esporta, o si punta a un file di config con
`APP_CONFIG_FILE_PATH`. **Breaking a runtime**: un'app che partiva con variabili mancanti ora non parte.

**`ReadConfig` usa un'istanza viper propria**, non quella globale del package `viper`. La globale
sopravviveva alla chiamata: una seconda `ReadConfig` nello stesso processo ne ereditava i default, e il
CLI (`cli.Execute`, che faceva `viper.Unmarshal` sulla stessa globale) poteva trovarsi la config
dell'app dentro il proprio `TaskConfig`; ora anche il CLI ha un'istanza sua. **Breaking a runtime, non
di compilazione:** un'app che dopo l'avvio legge `viper.GetString(...)` & co. riceve ora i valori zero.
La migrazione è leggere i campi della propria sezione `app:` (la `*A` che `Boot` supplisce a fx);
`grep -rn "viper\." --include='*.go' .` trova i siti.

Il sottoalbero `config:` ha **due sole sezioni**, imposte dalla libreria:

```yaml
log:
  level: info
  enableJSON: true
config:
  app:                 # -> il type param A di Boot
    ...
  services:            # -> il type param S di Boot
    mongo: { ... }
    api:   { ... }
```

Le struct usano i tag `yaml:` + `mapstructure:` (+ `validate:` per la validazione all'avvio).
Negli errori il campo è nominato con la sua chiave `mapstructure` — `dataType`, non `DataType`:
è la riga dello YAML da correggere.

### Regole che i tag non esprimono — `IValidate`

Riferimenti incrociati fra sezioni, regole condizionate dal tipo di un'entità referenziata,
coerenza fra liste: cose che nessun tag `validate:` sa dire. La sezione che ne ha implementa

```go
type IValidate interface{ Validate() error }
```

e `Boot` la chiama **dopo `ReadConfig` e prima del `Supply`**, su entrambe le sezioni (`app` e
`services`), fermando l'avvio con un `Fatal` se l'errore non è nil. È opzionale: `Boot` fa una
type assertion, quindi le app che non ne hanno bisogno non cambiano nulla.

Con più violazioni conviene aggregarle (`errors.Join`) invece di far scoprire la seconda solo
dopo aver corretto la prima.

> Non serve — e non va scritto — un `core.Invoke(func(cfg *AppConfig) error { return cfg.Validate() })`
> in `main()`: funzionerebbe (gli invoke girano prima dei `Module`), ma sarebbe convenzione e non
> garanzia — dipende dall'ordine di registrazione, è dimenticabile, e l'errore uscirebbe inquadrato
> nel grafo fx invece che come un Fatal come tutti gli altri.

> **Attenzione alle maiuscole:** viper abbassa ricorsivamente le chiavi (`selfFeed:` nello YAML
> arriva come `selffeed`). Per questo `properties.Properties` e `BindProps` confrontano le chiavi
> case-insensitive.

---

## Error handling

Tutte le funzioni pubbliche ritornano `(*T, *core.Error)`. Il `core.Error` porta
`StatusCode`, `Ambit`, `Code`, `Message` e una **causa non esportata**.

Il catalogo dei codici emessi da questa libreria è in **[ERRORI.md](ERRORI.md)**. `core.Ambit`
(`"go-core-app"`) è l'ambito da mettere con `WithAmbit` sugli errori nati **dentro** una libreria
go-core: i costruttori base riempiono `Ambit` con l'`AppName`, cioè con l'app che *riceve* l'errore,
quindi senza sovrascriverlo un guasto della libreria si presenta come un errore dell'applicazione e
chi legge il log non sa dove guardare. Ogni lib go-core ha la propria costante `Ambit` e il proprio
`ERRORI.md`.

Dentro una libreria gli errori si costruiscono con **`core.AmbitErrors`**, dichiarato una volta per
package, così l'ambito non si può dimenticare sul singolo sito:

```go
var errs = core.AmbitErrors{Ambit: Ambit}

return errs.Tech(CodeAcquire).WithCause(err)      // 500
return errs.Business(CodeSort).WithCause(err)     // 422
return errs.NotFound().WithCause(sql.ErrNoRows)   // 404
```

`Error()` ritorna il `Message`, o il `Code` se il messaggio è vuoto.

L'API è **un costruttore base per status + modificatori ortogonali**, uno per campo, componibili in
qualsiasi ordine:

```go
core.TechnicalError()   // HTTP 500, Code TECH500
core.BusinessError()    // HTTP 422, Code BUS422
core.NotFoundError()    // HTTP 404, Code NOT-FOUND, messaggio di default

    .WithCode(code)      // codice applicativo
    .WithMessage(msg)    // messaggio esposto (è ciò che Error() ritorna e ciò che finisce nel body)
    .WithAmbit(ambit)    // ambito, che i costruttori base riempiono con AppName
    .WithCause(err)      // errore originante → raggiungibile da errors.Is / errors.As
```

```go
return core.TechnicalError().WithCause(err)                              // Message = err.Error()
return core.TechnicalError().WithCode("MONGO-GOBF-ERRCUR").WithCause(err)
return core.BusinessError().WithCode("ERR-SORT").WithCause(err)
return core.NotFoundError().WithCause(mongo.ErrNoDocuments)
return core.TechnicalError().WithCode("SEQ-INV").WithMessage("sequence is not an integer")
```

**`WithCause` riempie il messaggio se è vuoto**, quindi passare l'errore rende `WithMessage`
superfluo nel caso comune. Non lo sovrascrive mai: un messaggio esplicito vince sempre, e l'ordine
fra `WithMessage` e `WithCause` è indifferente.

> I costruttori combinatori `TechnicalErrorWithError`, `BusinessErrorWithError`,
> `TechnicalErrorWithCodeAndMessage`, `BusinessErrorWithCodeAndMessage` **non esistono più**.
> Migrazione meccanica: `XxxErrorWithError(e)` → `XxxError().WithCause(e)`,
> `XxxErrorWithCodeAndMessage(c, m)` → `XxxError().WithCode(c).WithMessage(m)`; dove
> `m == e.Error()` le due si fondono in `.WithCause(e)`.

**`Unwrap()` non ritorna mai nil.** Senza di essa la catena si interromperebbe sul `core.Error`:
`errors.Is`/`errors.As` compilerebbero comunque, ma il ramo che ne dipende non verrebbe mai preso —
un bug che non si manifesta come errore. Se non è stata allegata una causa reale, `Unwrap`
**sintetizza** una foglia dai `Code`/`Message` correnti.

Il campo `cause` è **non esportato di proposito**: `encoding/json` e il codec bson ignorano i campi
non esportati, quindi il body della risposta HTTP e il documento persistito restano identici.
`Error()` ritorna il `Message` (o il `Code`, se il messaggio è vuoto); `core.Error.Log` emette la causa reale come campo
strutturato `cause`.

```go
if appErr != nil {
    appErr.Log(op, core.F("id", id), core.F("collection", "people"))
    return appErr
}
```

Nelle API `coreapi.ManageBusinessError()` converte il `core.Error` in una error response Huma.

### Interoperabilità con tpm-common (`util.TpmError`)

`*core.Error` **soddisfa `util.TpmError`** di tpm-common, quindi si passa senza conversioni a codice
che si aspetta un TpmError (le librerie tpm-*):

| `util.TpmError` | `core.Error` |
|---|---|
| `GetStatusCode()` | `StatusCode` |
| `GetErrCode()` | `Code` |
| `GetCategory()` | **`Ambit`** |
| `GetTs()` | istante di costruzione (RFC3339, campo non esportato: il JSON non cambia) |
| `ErrorPolicy(ps, def)` | `util.ErrorPolicyByCategory(Ambit, ps, def)` |
| `Error()` | invariato: il `Message` |

La categoria è l'ambito: le categorie di gestione di tpm-common (`fatal`/`system`/`error`) non le
legge nessun modulo GPA, mentre l'ambito dice da dove viene l'errore. Un `ErrorPolicy` configurato su
quelle tre non trova quindi un `core.Error` e ricade sul default.

Il giro opposto è **`core.FromTpm(err)`**, per un'app che chiama una libreria tpm-* e ritorna
`(*T, *core.Error)`:

```go
if err := tpmClient.Do(ctx); err != nil {
    return nil, core.FromTpm(err)   // status, codice e timestamp del TpmError; causa = err
}
```

Un `*core.Error` nella catena torna com'è; un TpmError diventa un `core.Error` col suo status, codice
e timestamp, la categoria come `Ambit` (salvo che sia vuota o `fatal`/`system`/`error`: lì resta
`AppName`) e come `Message` il testo dell'errore avvolto, senza il prefisso `[categoria:codice]` di
`TpmError.Error()`; ogni altro errore diventa un `TechnicalError`; `nil` → `nil`. In go-core-api un
TpmError ritornato da un handler esce come `DefaultError` col suo status invece di un 500.

---

## Dependency Injection (uber/fx)

I costruttori seguono il pattern `NewXxx` con param/result object `core.In` / `core.Out` — alias
esportati di `fx.In`/`fx.Out`, usabili al posto loro per non importare `go.uber.org/fx` nei package
applicativi (devono restare **alias** `=`, non defined type, o dig non riconosce il marker).

| Primitiva | Uso |
|---|---|
| `core.Provide(ctor, modes...)` | costruttore |
| `core.ProvideAs[T](ctor, modes...)` | costruttore fornito come interfaccia `T` |
| `core.ProvideNamed(ctor, name, modes...)` / `ProvideAsNamed[T]` | istanza con nome dig |
| `core.Supply(value, modes...)` | valore già costruito |
| `core.Invoke(fn, modes...)` | esecuzione all'avvio |
| `core.Populate(&target, modes...)` | estrazione di un'istanza dal grafo |

Il parametro variadico `modes` è il **gating**: la registrazione avviene solo se `core.Mode`
(`os.Getenv("MODE")`) è fra quelli indicati; nessun mode = sempre.

### Scope: `Module` e `ModuleClosed`

`core.Module(name, register)` e `core.ModuleClosed(name, register)` raggruppano in un `fx.Module(name)`
tutte le registrazioni fatte dentro `register`. Oltre al namespacing del grafo e dei log fx,
definiscono la **visibilità**:

| Primitiva | Chi la usa | Supply | Provide |
|---|---|---|---|
| `core.Module` | **driver** (mongo, sql, redis) e registrazioni dell'app | privati (`fx.Private`) | esportati |
| `core.ModuleClosed` | **sottosistemi chiusi** (api, kafka, batch) | privati | privati |

Un driver esiste per dare un handle all'app, quindi espone il `*Service` e tiene privata la config.
Un sottosistema chiuso consuma i seam dell'app (rotte+business, `Handler`/`Transformer`,
`ITaskRunner`) e non le espone nulla.

**L'unica config iniettabile in tutto il grafo è quella applicativa**, supplita da `core.Boot` nello
scope root. Dall'esterno verso l'interno attraversa il confine tutto ciò che è esportato a root
(il business dell'app, il `*coremongo.Service`, i runner); dall'interno verso l'esterno nulla — un
seam pubblico si esprime registrandolo *fuori* dallo scope.

Conseguenza voluta: due moduli fratelli possono supplire lo **stesso tipo** senza `duplicate provide`,
e un `Supply` a root convive con l'omonimo privato di un modulo (che vince per i propri costruttori).

`batch.Module`, `coreapi.Module` e `corekafka.Module` usano già `ModuleClosed` internamente — non
ri-avvolgerli a mano.

**Annidamento.** Un `Module` scritto dentro un `ModuleClosed` sta **dentro il confine**: ne condivide lo
scope, quindi ciò che registra è privato al sottosistema come il resto (non si apre un `fx.Module` figlio,
perché fx non sa esprimere "esportato al solo genitore"). Un `Module` annidato in un `Module` aperto è
suo **figlio**: ne vede i `Provide` privati e compare sotto di lui nel grafo. Prima entrambi finivano a
root come moduli fratelli, e ciò che era stato scritto dentro un sottosistema chiuso diventava
iniettabile dall'app.

#### `core.Private` — granularità dentro un `Module`

```go
core.Module("kafka-producer", func() {
    core.Supply(cfg.Server)           // privato: in un Module i Supply lo sono già
    core.Private(driver)              // la driver.Factory resta dentro
    core.Provide(newProducer)         // il servizio esce
})
```

`core.Private(register)` rende privati i soli `Provide` registrati nella closure, mentre il modulo
continua a esportare gli altri. Serve quando il gruppo di registrazioni che compone un servizio
contiene sia il servizio — che l'app inietta — sia i suoi **ingranaggi**, che non le servono e che due
moduli fratelli potrebbero fornire entrambi: senza, l'unica granularità sarebbe il modulo intero (o
tutto esportato con `Module`, o niente con `ModuleClosed`), e un ingranaggio esportato da due
sottoalberi è un `duplicate provide`. In-tree lo usa `corekafka.ProducerModule` per la `driver.Factory`.

Panica fuori da un `Module`/`ModuleClosed`: a root non esiste uno scope da cui nascondersi, e non fare
nulla in silenzio sarebbe la risposta peggiore.

### `core.ProvideStruct` — costruttore sintetizzato

```go
func ProvideStruct[T any, R any](mk func(*T) R, owner string, props Properties, group string, modes ...string)
```

Fornisce a fx un costruttore sintetizzato (`reflect.StructOf` + `MakeFunc`) per il tipo struct `T`:
dig vede solo un param object con le **sole dipendenze**, quindi i campi di configurazione non
richiedono tag DI. È il meccanismo condiviso da `go-core-kafka` (Handler/Transformer) e
`go-core-batch` (task runner).

| Tag sul campo | Trattamento |
|---|---|
| `inject:""` / `inject:"nome"` | dipendenza fx (tradotta in `name:"nome"` per dig) |
| `from:"gruppo"` | dipendenza da un value group (tradotta in `group:"gruppo"`) |
| `optional:"true"` | dipendenza opzionale |
| `prop:"chiave"` (+ `default:`, `validate:`) | property applicativa, mappata da `BindProps` |
| **nessun tag** | campo di lavorazione: ignorato da dig e dal binding, resta a zero |

```go
type mioRunner struct {
    Data    data.IData `inject:""`
    Soglia  int        `prop:"soglia" default:"100" validate:"gt=0"`
    counter int        // campo di lavorazione
}
```

Combinazioni illegali (`prop:` + `inject:`, `from:` con nome, tag DI su campo non esportato) →
**panic al wiring**. Una dipendenza nil-abile mancante produce un errore che nomina owner, campo e
tipo, invece del `reflect.makeFuncStub` di fx. Una struct data a `ProvideStruct` **non deve
embeddare `core.In`**: è un errore al wiring. `core.In` resta quello di sempre nei param object dei
costruttori scritti a mano passati a `core.Provide`.

---

## Properties applicative

`properties.Properties` (`map[string]any`) è il blocco di configurazione applicativa — il `properties:` di
un processor Kafka o di un task batch. I valori conservano il tipo YAML nativo; le chiavi sono
risolte **case-insensitive**.

```go
properties.BindProps(&target, props)   // mapping sui campi `prop:` (via ProvideStruct nel caso normale)

props.Has("k")
props.GetString("k", "def")
props.GetInt("k", 0)
props.GetBool("k", false)
props.GetDuration("k", 30*time.Second)
```

Il modo raccomandato è il mapping sui campi `prop:`: il decode avviene al wiring, quindi un valore
non convertibile o un `required` mancante fa **fallire l'avvio** invece di degradare in silenzio sul
default. I getter restano per le properties dinamiche, non strutturate.

---

## Eredità fra livelli di configurazione

```go
properties.Inherit[T](dst, src *T)   // dst eredita da src, campo per campo
properties.IsZeroStruct[T](v T) bool
```

Implementano l'eredità fra due livelli di config **omologhi** (stesso tipo Go): il blocco globale e
quello che lo sovrascrive — `server.consumer` e `processors[].consumer` di go-core-kafka, e ogni
altro default condiviso raffinato per istanza. Regola applicata a ogni campo:

| Tipo | Regola |
|---|---|
| `*T` nil | eredita (ed è il modo di sovrascrivere con un valore "spegnente": `0`, `false`, `1`) |
| stringa vuota, numero `<= 0` | eredita |
| `map` | si **fonde** chiave per chiave (dst vince) |
| `slice` | vuota eredita, altrimenti sostituisce |
| `bool` | **mai** (false è indistinguibile da "non scritto": serve `*bool`) |
| struct | ricorsione |
| struct senza campi esportati (`time.Time`) | valore atomico: eredita se è a zero |
| altro | **panic** |

Il panic è voluto: il silenzio alternativo è un campo che non eredita senza che nulla lo segnali.
I **default** non passano da qui e restano espliciti — lì il valore è specifico del campo.

---

## Lock distribuito

Non è più qui: sta in **`go-core-locker`**, che ha un solo motore e quattro backend
(mongo, sql, redis, in-process) più la suite di conformità che li tiene allineati.

## Paginazione e sort — `core/page`

```go
paging := page.InitPaging(nil, pageSize, pageNumber, 0)
sort, err := page.ParseSort("name:asc,createdAt:desc")
```

`ParseSort` accetta solo campi che sono **identificatori** (lettere, cifre, `_`, segmenti separati da
`.`: `page.ValidSortField`): il sort arriva da un query param e finisce in un `ORDER BY` SQL o in una
chiave bson. `SortRequest.Validate()` fa lo stesso controllo su una richiesta costruita a mano, ed è
ciò che chiamano i builder di go-core-sql e go-core-mongo.

`*page.Paging` porta `PageSize`, `CurrentPage`, `TotalCount`, `TotalPages`, `HasNext`, `HasPrevious`
e li mantiene coerenti (`SetTotalItems`, `IncCurrentPage`, …). È il tipo che i CRUD di go-core-mongo
e go-core-sql riempiono, e che `paging.GeneratePageResponse` di go-core-api traduce negli header di risposta.

---

## Autorizzazione

Non è più qui: sta in **`go-core-auth`**, che ha un solo engine e tre sorgenti di ACL
(mongo, sql, yaml) più il middleware HTTP. Da qui è uscita anche la dipendenza diretta da
`go.yaml.in/yaml/v3`, che aveva quel solo utente.

---

## Validazione

```go
var Validator = validator.New()   // go-playground/validator, traduzione italiana

if appErr := core.ValidateStruct(input); appErr != nil {
    return appErr
}
```

Ritorna un `core.Error` con codice `ERR_VALIDATION` che **conserva la causa**: la
`validator.ValidationErrors` originale è recuperabile con `errors.As`, senza parsare il messaggio.
La validazione della config all'avvio passa da qui; le regole che i tag non sanno esprimere
passano invece da `IValidate` (vedi "Configurazione").

Il nome del campo negli errori è la chiave `mapstructure` quando c'è (`dataType`), il nome Go
altrimenti — i DTO delle API, che i tag `mapstructure` non li hanno, non cambiano.

---

## Concorrenza

```go
a, b, appErr := utils.ConcurrentTwo(taskA, taskB)                     // due task eterogenei
res, appErr := utils.ConcurrentN(items, 8, func(i T) (R, *core.Error) { ... })
```

`ConcurrentN` esegue `fn` su ogni item con al massimo `concurrency` goroutine in parallelo
(`concurrency <= 0` = nessun limite); i risultati mantengono l'ordine degli input e viene ritornato
l'errore del primo item fallito in ordine di posizione. Un panic di un task diventa un
`TechnicalError` con codice `CONCURRENT-PANIC` invece di terminare il processo.

---

## HTTP client strumentato

```go
client := httpx.GenerateHttpClientWithInstrumentation("nome-servizio")
ctx = httpx.AddEndpointNameMetrics("get-person", ctx)
```

Il client porta trace OTel e metriche per endpoint; `AddEndpointNameMetrics` etichetta la chiamata
nel context. Ha un timeout per richiesta di `httpx.DefaultHttpClientTimeout` (30s), sovrascrivibile
con un secondo argomento (`GenerateHttpClientWithInstrumentation("svc", 5*time.Second)`): un
`http.Client` a zero non ne ha, e un upstream che non risponde bloccava il chiamante per sempre.

---

## CLI task runner

Per i binari one-shot (non fx-server):

```go
type ITaskRunner interface {
    Execute(ctx context.Context) error
}

cli.Execute[mioTask]()   // costruisce il comando cobra, flag auto-derivate, esegue e termina
```

`cli.TaskConfig` porta la config del task; le flag sono definite automaticamente dai campi.

- Il task gira **a grafo avviato**, dopo gli `OnStart` di tutti i servizi: prima partiva al momento
  dell'`Invoke`, e poteva usare un client Mongo o SQL non ancora connesso.
- **Un errore di `Execute` fa uscire il processo con 1** (`fx.ExitCode`), come un errore di flag o di
  config. Prima `Execute()` non ritornava nulla e un task fallito usciva con 0. Il `ctx` è cancellato
  all'arresto (SIGTERM): un task lungo lo osserva e smette.
- Nessun `log.Fatal` nella libreria: gli errori di binding, decode e livello di log risalgono a
  `cli.Execute`, che li stampa ed esce con 1.

**Migrazione (breaking, di compilazione):** `func (t *mioTask) Execute()` →
`func (t *mioTask) Execute(ctx context.Context) error`.

---

## Metriche, tracing, health

- `observability.NewServerMetrics` (via `core.WithServerMetrics`) espone `/metrics` (Prometheus) e `/health`
  su `0.0.0.0:2112`. Indirizzo, `read-header-timeout` e pprof si configurano dalla sezione YAML
  **`metrics:`**, che è **facoltativa** — ometterla dà esattamente `0.0.0.0:2112` con pprof spento:

  ```yaml
  metrics:
    host: 0.0.0.0            # default: tutte le interfacce (Prometheus scrapa l'IP del pod)
    port: 2112               # default
    pprof: false             # default: /debug/pprof/* NON registrato
    read-header-timeout: 5s  # default
  ```

  Con `pprof: true` il server monta `observability.ProfilingHandler()`, quindi `/debug/pprof/goroutineleak`
  (profilo GA da Go 1.27) diventa raggiungibile su `:2112` e mostra le label del framework
  (`batch_job`, `batch_worker`, `kafka_consumer`). Non è un blank import: `_ "net/http/pprof"`
  registrerebbe su `http.DefaultServeMux`, che questo server non è — gli handler sarebbero
  irraggiungibili e insieme pronti a diventare pubblici se una dipendenza servisse quel mux.
  **In mode API il gate è un altro**: lì la porta è quella pubblica dell'API e pprof si accende
  solo con `develop-mode: true` di `go-core-api`.
- Il ciclo di vita del server è **`httpx.ServeOnLifecycle(lc, sh, srv, name)`**, lo stesso usato
  da `go-core-api`: listen in `OnStart` (una porta occupata fa fallire l'avvio), `Shutdown` col
  context dell'hook, e un server che muore a regime **fa uscire il processo** (codice 1) invece di
  lasciarlo vivo senza servire nulla. `core.WaitContext(ctx, &wg)` è l'attesa limitata di un
  `OnStop` (true = drenato, false = deadline scaduta).
- `observability.NewTracer` (via `core.WithTracing`) configura l'export OTLP. Metriche e tracce portano
  `service.name` = `AppName` e `service.version` = `BuildVersion` (`OTEL_SERVICE_NAME` e
  `OTEL_RESOURCE_ATTRIBUTES` vincono sulle tracce). **Il tracing si spegne dall'ambiente**, con un
  `Info` al boot che dice perché: `OTEL_SDK_DISABLED=true` (la variabile della spec OTel, che l'SDK
  Go non legge da sé; un valore diverso da `true`/`false` dà un Warn e lascia acceso),
  `OTEL_TRACES_EXPORTER=none` (prima scartava l'export ma il provider registrava comunque ogni
  span), e **l'assenza di una destinazione** — né `OTEL_TRACES_EXPORTER` né
  `OTEL_EXPORTER_OTLP_[TRACES_]ENDPOINT`. Quest'ultimo è **breaking**: prima autoexport ricadeva su
  `localhost:4318`, quindi in locale ogni export falliva (`traces export: ... connection refused`)
  e chi aveva un collector in ascolto lì senza scriverne l'endpoint ora deve impostare
  `OTEL_EXPORTER_OTLP_ENDPOINT`. Da spento il propagator resta installato (un `traceparent` in
  ingresso arriva comunque alle chiamate in uscita), e a tracing acceso gli errori dell'SDK vanno su
  zerolog (`Warn`, `component=otel`) invece che sul log stdlib. Le metriche Prometheus non sono
  toccate da nessuna di queste variabili.
- `observability.SlogHandler(component)` è uno `slog.Handler` che scrive su zerolog col livello tradotto e il
  campo `component`: il ponte per le dipendenze che loggano con slog o con un'interfaccia della
  stessa forma (`gocron.WithLogger(slog.New(observability.SlogHandler("gocron")))`).
- `GOMEMLIMIT` è impostato automaticamente dai limiti del cgroup quando l'app gira in container.

---

## Build-time injection

Le build iniettano i metadati di versione direttamente sulle var di questo package, **non** su
quelle di `main`:

```
-X github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app.BuildVersion=$(cat VERSION) \
-X github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app.SHA=$(cat SHA) \
-X github.com/GPA-Gruppo-Progetti-Avanzati-SRL/go-core-app.BuildDate=`date +%Y-%m-%dT%T%z`
```

L'app quindi **non** dichiara var `BuildVersion`/`SHA`/`BuildDate` in `package main` e non le
riassegna: farlo azzererebbe il valore messo dal linker. `AppName` non si inietta affatto, lo
imposta `core.Boot`. Se i ldflags mancano (build locale), `Boot` riempie i campi vuoti da
`debug.ReadBuildInfo()`. I valori sono stampati all'avvio insieme a versione di Go, OS, architettura,
`NumCPU`, `GOMAXPROCS` e `GOMEMLIMIT`.

---

## Filtri a struct taggata — `utils.TaggedFields`

`utils.TaggedFields(v, keyTag, opTag)` ritorna i campi di una struct filtro che portano entrambi i
tag (saltando quelli `omitempty` a zero): è lo scheletro dei filter builder di go-core-mongo
(`field:`/`operator:`) e go-core-sql (`col:`/`op:`). Un campo non esportato con i tag è un errore,
non un panic.

---

## Utility

`utils.Encrypt`/`utils.Decrypt` (AES-GCM; `Decrypt` prende l'**hex** di ciò che `Encrypt` ritorna —
è il formato del token di go-core-auth), le conversioni data/ora (`StringToDate`, `DateToString`,
`NowTime`, `GetMidnight`, …) — le `StringTo*` ritornano tutte `(valore, *core.Error)`: `""` è
l'assenza (nil o tempo zero, senza errore), una stringa malformata è `ERR-DATE`. Prima
`StringToDatePtr`/`StringToDateTime`/`StringToDateTimePtr` davano nil o tempo zero anche lì, e una
data sbagliata diventava una data assente; la migrazione è di compilazione,
`utils.GetHostname` (letto una volta, `"unknown"` se il sistema non lo dà — è la stessa fonte di
`locked_by`/`executed_by` e di `task_logs.hostname` in go-core-batch), `core.FormatBytes`.

---

## Comandi

```bash
go build ./...
go test ./...
go test -race -count=2 ./...
go vet ./...
```
