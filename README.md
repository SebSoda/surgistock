# SurgiStock — Sistema de Inventario Quirúrgico

Backend en **Go puro** con **SQLite embebido** y plantillas server-side. Sin Node, sin React, sin frameworks: un solo binario autónomo.

El bosquejo original en React se conserva como referencia en [`legacy-react/`](legacy-react/) (no se ejecuta ni se compila).

## Qué corrige respecto al bosquejo original

| Zona débil del bosquejo React | Solución en Go |
|---|---|
| Stock en memoria del navegador (localStorage) | SQLite con libro mayor inmutable (`stock_movements`) y saldo materializado (`stock_levels`) |
| Stock negativo posible | El movimiento y el saldo se aplican en la **misma transacción**; se rechaza si el saldo resultante es negativo |
| SKU generado en cliente con colisiones | Secuencia atómica por prefijo + **hash del ID de categoría**: `EP-PM-7F2X-1000`. Dos categorías con las mismas iniciales nunca comparten prefijo |
| Renombrar categoría editaba cada producto (duplicación) | Claves foráneas: renombrar es un `UPDATE` en un nodo; los productos apuntan por FK |
| Compatibilidad almacenada en un solo sentido | Tabla `compatibility` bidireccional con `CHECK (product_id <> compatible_product_id)` |
| IDs frágiles tipo `cat-gestión-de-implantes...` | IDs opacos (`prd_`, `cat_`, `mov_`) + SKUs legibles separados |
| Precios en coma flotante | Dinero en **centavos** (`INTEGER`), conversión solo al renderizar |
| Sin trazabilidad de vencimientos | Lotes con FEFO, vencimiento, proveedor y ciclo de esterilización |
| Sin fotografías de producto | Galería por producto (hasta 6 imágenes, JPG/PNG/WebP/GIF, 5 MB) guardadas en disco y validadas por contenido real |
| Carga manual de cada producto de una factura | **Importar recibo**: Gemini lee las fotos, extrae los productos a una bandeja auditable y al confirmar crea las fichas con entrada de stock |
| Productos sin categoría quedaban sueltos | Categoría **General** idempotente al arrancar; es el destino por defecto de los ítems sin clasificar |
| Sin auditoría | `audit_log` registra alta/edición/baja/movimientos con before/after JSON |
| CSV generable con inyección de fórmulas | Saneado anti formula-injection (`=`, `+`, `-`, `@`), BOM UTF-8, CRLF |

## Arquitectura

```
cmd/server         → binario HTTP (graceful shutdown, slog JSON)
cmd/importlegacy   → importador del JSON exportado por el React original
internal/domain    → entidades y reglas puras (sin I/O)
internal/store     → SQLite: lecturas, migraciones embebidas
internal/service   → casos de uso y transacciones (SKU, stock, categorías)
internal/web       → handlers, plantillas html/template, CSS/JS estáticos
migrations/        → esquema SQL embebido con embed.FS
```

## Requisitos

- Go 1.23+ (probado con 1.27)
- Nada más: el driver SQLite es puro Go (`modernc.org/sqlite`), no requiere CGO

## Ejecutar

No hace falta configurar ninguna clave para arrancar. La primera vez se genera
una clave maestra local en `<data>/master.key`; se reutiliza en los siguientes
arranques y cifra la API key de Gemini y los respaldos. Conserva ese archivo:
sin él, los respaldos cifrados y la API key guardada no se pueden recuperar.

```powershell
go run ./cmd/server
# o compilar y correr:
go build -o bin/surgistock.exe ./cmd/server
./bin/surgistock.exe
```

Abre `http://127.0.0.1:8080`. En una base vacía entra con **`admin` / `admin`**
(rol Socio) y cámbiala en «Mi cuenta». El catálogo demo se crea automáticamente
si la base está vacía.

### Rutas de datos

Las rutas se resuelven a absolutas para que el servidor escriba siempre en el
mismo lugar, sin importar desde qué directorio se ejecute:

1. `SURGISTOCK_DATA_DIR`, si está definida.
2. La raíz del módulo Go (subiendo desde el directorio actual).
3. El directorio del ejecutable; si está en `bin/`, su padre.

Dentro de esa raíz viven `surgistock.db`, `uploads/`, `backups/` y `master.key`.

### Flags / variables de entorno

| Flag | Variable | Por defecto | Descripción |
|---|---|---|---|
| — | `SURGISTOCK_MASTER_KEY` | clave local automática | Opcional: 64 hex, base64 o frase; si se omite se usa `<data>/master.key` |
| — | `SURGISTOCK_DATA_DIR` | raíz del módulo | Raíz de datos (db, uploads, backups) |
| `-addr` | `SURGISTOCK_ADDR` | `127.0.0.1:8080` | Dirección de escucha. Si se define `PORT` (Render, Railway, Fly), escucha en `0.0.0.0:$PORT` |
| `-db` | `SURGISTOCK_DB` | `<data>/surgistock.db` | Archivo SQLite (se crea solo) |
| — | `SURGISTOCK_UPLOADS` | `<data>/uploads` | Directorio de imágenes de producto |
| — | `SURGISTOCK_BACKUPS` | `<data>/backups` | Directorio de respaldos cifrados |
| — | `SURGISTOCK_BACKUP` | `true` | Respaldo diario con `VACUUM INTO` + cifrado |
| — | `SURGISTOCK_BACKUP_RETENTION` | `7` | Respaldos que se conservan |
| `-seed` | `SURGISTOCK_SEED` | `true` | Cargar catálogo demo si la base está vacía |
| — | `SURGISTOCK_ADMIN_USER` | `admin` | Usuario inicial si no hay cuentas |
| — | `SURGISTOCK_ADMIN_PASSWORD` | `admin` | Contraseña inicial; cámbiala al entrar |

### Despliegue en LAN

El binario escucha solo en loopback. Para acceder desde la red (o por VPN) se
usa Caddy con TLS interno:

```powershell
caddy run --config deploy/Caddyfile
```

Ver `deploy/Caddyfile`. No expongas el puerto 8080 directamente: sin TLS, las
cookies de sesión no pueden ser `Secure` y el login quedaría inutilizable.

### Demo en Render (plan free)

El repositorio incluye `Dockerfile` y `render.yaml`. El plan free de Render no
tiene disco persistente: al reiniciar o redesplegar, la base SQLite se crea de
nuevo y el catálogo demo se vuelve a sembrar. Es lo esperado para una demo.

Atajo: <https://render.com/deploy?repo=https://github.com/SebSoda/surgistock>

1. En Render: **New → Blueprint**, conecta `SebSoda/surgistock` y aplica. Si el
   nombre `surgistock` ya está ocupado en `onrender.com`, Render pedirá otro.
2. Cuando lo pida, define `SURGISTOCK_ADMIN_PASSWORD` con una contraseña real
   (no dejes `admin`).
3. Espera el build y abre la URL `https://surgistock-xxxx.onrender.com`.
4. Entra con `admin` y la contraseña elegida.

El servicio free se suspende tras unos 15 minutos sin uso; la primera visita
tarda alrededor de un minuto en despertarlo. El login se pierde al reiniciar
porque las sesiones viven en la base efímera.

Para conservar datos entre reinicios hace falta un plan pagado con un disco
persistente montado en `/app/data`, que es el valor de `SURGISTOCK_DATA_DIR` en
`render.yaml`. Si prefieres crear el servicio a mano: **New → Web Service →
Docker**, health check `/healthz` y las mismas variables del blueprint.

## Usuarios, roles y acceso

El sistema exige sesión para todo salvo `/login`, `/healthz` y los archivos
estáticos.

- **Primera cuenta**: si no hay usuarios, al arrancar se crea **`admin` / `admin`**
  (rol Socio) para entrar por primera vez. Es una credencial de arranque para
  LAN/VPN: cámbiala en «Mi cuenta» cuanto antes. Puedes definir
  `SURGISTOCK_ADMIN_USER` y `SURGISTOCK_ADMIN_PASSWORD` antes del primer
  arranque para usar otras credenciales. Si la base ya tiene usuarios, esas
  variables **no se aplican**: usa `/usuarios` (reset por Socio) o
  `/seguridad/password`.
- **Roles con funciones por defecto**:
  - **Socio**: todo, incluidos costos, ajustes, usuarios, auditoría y respaldos.
  - **Almacén**: catálogo, stock, categorías e importaciones; no emite
    documentos ni administra cuentas.
  - **Facturación**: documentos, clientes y cobranza; consulta inventario e
    importaciones sin editarlos.
  - **Doctor**: solo consulta el catálogo, sin costos ni facturación.
  No hay editor granular de permisos: el rol determina el conjunto completo y
  el servidor lo valida en cada ruta.
- **Sin 2FA ni bloqueo por intentos**: el acceso es usuario + contraseña con
  hash argon2id. La protección perimetral depende de Caddy/TLS y de la LAN/VPN;
  no expongas el puerto 8080 a internet.
- **Sesiones**: cookie `HttpOnly`, `SameSite=Lax`, `Secure` cuando hay TLS, y
  vigencia absoluta de 12 h. En la base solo se guarda el SHA-256 del token.
- **CSRF**: token por sesión en cookie + validación de `Origin` en métodos que
  mutan estado. Funciona sin JavaScript (no hay campos ocultos que mantener).
  Si accedes por un nombre/puerto distinto al que ve el servidor, define
  `SURGISTOCK_ALLOWED_ORIGINS` con la URL exacta (separada por comas).
- **Auditoría**: cada mutación registra usuario, IP, user-agent y snapshot
  antes/después cuando aplica. Visor en `/auditoria` (solo Socio).
- **Respaldos**: `GET /respaldo` (solo Socio) genera y descarga una copia
  cifrada. El archivo se descifra con la clave maestra local (`<data>/master.key`)
  o con `SURGISTOCK_MASTER_KEY` si la definiste.

## Documentos y cobranza

- **Clientes** (`/clientes`): paciente, clínica o aseguradora. El RIF se
  normaliza a `J-12345678-9`, se exige la estructura y se avisa si el dígito
  verificador no cuadra.
- **Documentos** (`/documentos`): cotización, nota de entrega y factura
  interna. Cada serie tiene su correlativo (`PRE`, `NE`, `FAC`, `NC`).
  - La **cotización** no mueve stock. Al **emitir** una nota o factura se
    descuenta inventario con FEFO y se registra qué documento originó cada
    movimiento.
  - Las líneas pueden ser **producto**, **servicio / mano de obra** u **otro**.
    Las de servicio no exigen producto y no tocan inventario; su IVA se elige
    por línea (gravado, exento o exonerado).
  - Si una factura o nota no tiene stock suficiente, se guarda como **borrador**
    y no se puede emitir. El detalle muestra los faltantes y permite
    **reintentar la emisión** cuando llegue el stock.
  - Las líneas que se aceptan **bajo pedido** se facturan ahora: se descuenta lo
    disponible y el resto queda pendiente. La vista `/por-pedir` permite
    recibir cantidades y descontar stock cuando llegue el producto.
  - La fecha de **operación** y la **entrega estimada de bajo pedido** son
    opcionales. Si no hay operación, no se imprimen.
  - Los emitidos no se editan. La anulación genera una **nota de crédito**,
    devuelve el stock entregado y anula los pendientes; nada se borra.
  - El documento congela cliente (nombre, tipo, RIF, teléfono, correo y
    dirección), líneas, costo, tasa e IVA en un snapshot.
- **IVA dual**: por defecto el precio se captura sin IVA y se suma al final.
  La casilla «incluyen IVA» permite capturar el precio final y despejar la
  base. Cada línea usa el tratamiento del producto (gravado, exento,
  exonerado) y el documento muestra `(E)` cuando corresponde.
- **Pagos** (`/documentos/{id}`): abonos en USD o Bs. con tasa congelada,
  saldo automático y estado `pagada` al llegar a cero. El IGTF se calcula por
  pago solo si está activo en Ajustes.
- **Cartera** (`/cuentas-por-cobrar`): documentos emitidos con saldo.
- **Libros**: `/libros/ventas.csv?mes=YYYY-MM` y
  `/libros/compras.csv?mes=YYYY-MM`, con BOM UTF-8 y neutralización de
  fórmulas para abrir en Excel sin riesgos.
- **Impresión/PDF**: la hoja del documento tiene CSS de impresión; el botón
  «Imprimir / PDF» abre el diálogo del navegador. El snapshot JSON es la
  fuente de verdad, no el PDF.
- **Aviso fiscal**: mientras no haya proveedor autorizado, el documento dice
  «Documento interno · no fiscal». La palabra «Factura» nunca se presenta como
  fiscal sin sello.

## Costos, IVA y lotes

- **Costo y precio son cosas distintas.** La importación de compras actualiza
  el **costo** del producto y del lote, nunca el precio de venta. El margen se
  calcula al vuelo y solo lo ven Socio y Almacén.
- **Facturas en bolívares**: los importes se convierten a USD con la tasa
  vigente en la fecha del recibo, que queda congelada en la importación. Si no
  hay tasa, la importación falla con un mensaje claro en lugar de guardar
  costos en cero.
- **IVA por producto**: `gravado` (16%), `exento` y `exonerado`, con referencia
  al decreto cuando aplica. El precio se guarda **sin IVA**. En los documentos
  de la Fase 3, exento y exonerado se imprimen con `(E)`.
- **FEFO real**: al despachar sin elegir lote, el sistema reparte la salida
  entre lotes del vencimiento más próximo al más lejano y registra un
  movimiento por lote con su costo. Los lotes vencidos **no se despachan**;
  el descarte manual sí puede retirarlos.
- **Vencimientos**: el dashboard muestra lotes vencidos y los que vencen en
  30/60/90 días. Los lotes sin stock no cuentan.
- **IGTF**: apagado por defecto. Se activa en `/ajustes` solo si el negocio es
  sujeto pasivo especial; se calcula por pago en divisas en la Fase 3.

## Importar datos del React original

Exporta el estado de `localStorage` a JSON con esta forma y ejecuta:

```powershell
go run ./cmd/importlegacy -file legacy-export.json -db data/surgistock.db
```

```json
{
  "products":  [{ "sku": "EP-PM-1000", "name": "...", "category": "cat-old-id", "compatibleIDs": ["prd-old-id"] }],
  "categories": [{ "id": "cat-old-id", "name": "...", "parentId": null }]
}
```

El importador crea categorías (raíces primero, luego hijos), productos y vínculos de compatibilidad en dos pasadas; es tolerante a duplicados (reutiliza lo existente).

## Rutas

| Ruta | Descripción |
|---|---|
| `/` | Catálogo compacto con búsqueda, categoría, stock y paginación |
| `/productos/nuevo` · `POST /productos` | Alta con datos esenciales; IVA, lotes, esterilización y categoría nueva en «Más opciones»; compatibilidad se gestiona en la ficha |
| `/productos/{id}` | Ficha: precio, movimiento de stock y secciones colapsables de lotes, movimientos, imágenes, edición, compatibilidad y baja lógica |
| `POST /productos/{id}/stock` | Movimiento (entrada/salida/ajuste/descarte); redirige con aviso y funciona sin JavaScript |
| `POST /productos/{id}/imagenes` · `…/imagenes/{imgId}/eliminar` | Subir (multipart, máx. 5 MB, sniffing de contenido) y eliminar imágenes; se sirven por `/uploads/{file}` |
| `/categorias` | Árbol N-nivel: crear, renombrar, eliminar con reasignación de productos, trasladar producto |
| `/importaciones` · `/importaciones/nuevo` · `POST /importaciones` | Bandeja de recibos importados; subida de hasta 4 fotos y análisis con Gemini |
| `/importaciones/{id}` · `POST …/guardar` · `POST …/factura` · `POST …/confirmar` · `POST …/reintentar` · `POST …/items/{itemId}/descartar` | Revisión editable de la factura digitalizada, categorías en lote, vínculo a productos existentes, confirmación con entrada de stock y reintento de análisis fallidos |
| `GET /importaciones/{id}/estado` | Progreso en vivo en JSON: etapa, porcentaje, modelo activo y traza de intentos (usado por la barra de carga) |
| `/ajustes` · `POST /ajustes/gemini-key` · `POST /ajustes/gemini-model` | API key de Gemini (guardada en la BD, enmascarada), elección del modelo gratuito y tasa de cambio |
| `/export.csv` | Reporte CSV respetando los filtros activos |
| `/healthz` | Health check JSON |

# Importar productos desde un recibo (Gemini)

La API key **no vive en el código ni en variables de entorno**: se guarda en la tabla `settings` de la base de datos y se configura desde `/ajustes`.

1. Abre `http://localhost:8080/ajustes` y pega tu API key de [Google AI Studio](https://aistudio.google.com/apikey).
2. Ve a **Importaciones → Importar recibo** y sube hasta 4 fotos del recibo (JPG/PNG/WebP/GIF, máx. 5 MB cada una).
3. Gemini extrae la factura y sus productos con un prompt estricto: no inventa datos, `unit_price_usd` solo si el precio está explícito en USD, cantidad por defecto 1. También lee proveedor, RIF/CIF/NIT, contacto, n.º de factura, fecha, moneda, subtotal, impuesto, total y notas.
4. La importación queda en la bandeja con estado `pendiente`, las fotos originales, la fecha/hora y el **JSON crudo como evidencia** (incluso si el análisis falla).
5. **Revisa y corrige la factura digitalizada**: todos los datos de la cabecera (proveedor, RIF, contacto, n.º de factura, fecha, moneda, totales y notas) y de cada ítem (nombre, código de factura, cantidad, unidad, precio, total de línea y notas) son campos editables. «Guardar cambios» no crea nada todavía.
6. La bandeja separa los ítems en **Ya registrados** (coinciden con el catálogo por código de proveedor, SKU, nombre o notas, con puntuación y motivo) y **Productos nuevos**. Puedes cambiar la coincidencia, vincular a otro producto o crear uno nuevo.
7. **Categorías en lote**: marca los productos con la casilla «Seleccionar» y aplica una categoría existente o escribe una nueva para todos a la vez.
8. Confirma: por defecto cada coincidencia **se vincula al producto existente y suma stock**; si lo prefieres, marca «Crear un producto nuevo». Los nuevos se crean con **entrada de stock** por la cantidad del recibo y precio solo si vino en USD (si no, quedan sin precio y no disponibles para venta). El `product_id` se guarda en el ítem del recibo.
9. Al vincular puedes marcar «Actualizar precio y notas»: actualiza solo precio y notas de la ficha existente, **nunca SKU, nombre ni categoría**. El `product_id` vincula el recibo y el proveedor queda registrado en `suppliers` + `product_suppliers` con el código usado en la factura, para reconocerlo en futuras compras.
10. La cabecera de la factura sigue siendo editable después de confirmar (`POST /importaciones/{id}/factura`); los ítems quedan bloqueados.

Los precios del catálogo se guardan **solo en USD**. La moneda de la factura es contextual: si no es USD, los importes no se convierten ni se guardan como precio de venta.

Si una importación falla, puedes reintentarla desde su detalle: las fotos se releen del disco. Los cambios quedan en `audit_log`.

### Modelos gratuitos y fallback automático

En `/ajustes` se elige el modelo primario entre los disponibles en la capa gratuita de la API básica (todos aceptan imágenes y salida JSON):

| Modelo | ID |
|---|---|
| Gemini 3.5 Flash-Lite (por defecto) | `gemini-3.5-flash-lite` |
| Gemini 3.6 Flash | `gemini-3.6-flash` |
| Gemini 3.8 Flash | `gemini-3.8-flash` |
| Gemini 4 Hydrogen | `gemini-4-hydrogen` |
| Gemini 3.1 Flash-Lite | `gemini-3.1-flash-lite` |
| Gemini 3 Flash (preview) | `gemini-3-flash-preview` |

Los modelos de pago (`gemini-4-carbon`, `gemini-4-argon`, `gemini-3.1-pro-preview`) no aparecen en el selector. El modelo por defecto está optimizado por Google para **parsing de documentos y extracción**.

Si la API responde `503 UNAVAILABLE` (saturación), `429 RESOURCE_EXHAUSTED` (cuota del modelo), `5xx`, `404` (modelo no habilitado para la key) o hay un error de red, el sistema prueba automáticamente el siguiente modelo de la cadena: máximo **4 intentos**, pausa breve entre modelos y presupuesto total de **150 s**. Una key inválida (`400/401/403`) aborta de inmediato sin reintentos.

Cada importación guarda el modelo que respondió y la traza completa de intentos (modelo, código HTTP, estado, motivo y duración), visible en el detalle del recibo y en el JSON de evidencia.

### Progreso en vivo y logs

El análisis corre en segundo plano: `POST /importaciones` responde de inmediato y redirige al detalle, donde una **barra de carga** muestra el avance (solicitud en cola, petición enviada, modelo que se está probando, reintento con otro modelo, depuración del JSON). La página consulta `GET /importaciones/{id}/estado` cada 1,5 s; al terminar se recarga sola. Sin JavaScript se puede recargar manualmente.

El terminal recibe logs estructurados con el ID de importación, la cadena de modelos, cada petición enviada, los fallos con código/estado/motivo, los reintentos con el siguiente modelo y el resultado final, por ejemplo:

```
INFO importación: análisis iniciado import=rimp_… cadena="gemini-3.5-flash-lite → gemini-3.6-flash → …"
INFO gemini: petición enviada import=rimp_… modelo=gemini-3.5-flash-lite intento=1/4 progreso=15
WARN gemini: modelo falló; se probará otro si es reintentable … codigo=503 estado=UNAVAILABLE siguiente=gemini-3.6-flash
INFO gemini: respuesta recibida import=rimp_… modelo=gemini-3.6-flash intento=2/4
INFO importación: análisis completado import=rimp_… estado=pendiente items=12 modelo=gemini-3.6-flash intentos=2
```

El sondeo de progreso se excluye del log HTTP para no inundar la consola. Si el servidor se reinicia a mitad de un análisis, al arrancar esas importaciones se marcan como `fallido` con un mensaje explicativo y quedan reintentables.

> **Seguridad**: si compartiste tu API key en un chat, correo o captura, rótala en AI Studio antes de usarla. La página de ajustes solo muestra un prefijo enmascarado y nunca registra el valor en los logs.

## Tests

```powershell
go test ./...
```

Cubren: SKU único y correlativo atómico, **prefijos a prueba de colisión de iniciales** (con test de distribución del hash), rechazo de stock negativo con saldo intacto, borrado de categoría con reasignación, compatibilidad bidireccional y rechazo de autovínculo, escape del CSV, ciclo completo de imágenes (principal automática, límite de 6, promoción al borrar, rechazo de nombres peligrosos), flujo de importación de recibos con Gemini falso (JSON válido/malformado/vacío, conservación del JSON crudo, confirmación con General por defecto, `product_id` persistente tras cambiar de categoría, stock y precio correctos, clave enmascarada), **revisión editable** (cabecera e ítems corregibles, categorías en lote con creación inline, cabecera editable tras confirmar, precios inválidos rechazados), **detección de duplicados** (código de proveedor, SKU, nombre exacto y equivalente, umbral 70, proveedor refuerza la puntuación, vínculo automático y elección manual), **vínculo a producto existente** (suma stock sin duplicar la ficha, actualización opcional solo de precio y notas, registro en `suppliers`/`product_suppliers`), **fallback de modelos** (503/429/5xx/404/red → siguiente modelo, key inválida sin reintentos, tope de 4 intentos, traza persistida), **progreso en vivo** (panel con la llamada en curso, endpoint de estado, etapa/porcentaje/modelo activo) y recuperación de importaciones interrumpidas por reinicio.

También se verifica el bootstrap **admin/admin**, la matriz de permisos por rol, el login correcto/incorrecto, CSRF, RBAC por ruta, la auditoría atribuible y el render compacto del catálogo, el alta y la ficha.

## Notas técnicas

- **SQLite**: WAL, `busy_timeout`, `foreign_keys=ON`, una sola conexión (las escrituras en SQLite son serializadas).
- **Dinero**: centavos `int64`; la tasa de cambio se versiona en `exchange_rates` con histórico.
- **Fechas**: texto RFC3339 UTC.
- **Imágenes**: binarios en `SURGISTOCK_UPLOADS` con nombre generado en servidor (`img_<hex>.<ext>`), validación por `http.DetectContentType` (no por extensión), límite de 5 MB y 6 por producto; la BD solo guarda metadatos (`product_images`). Si borras la imagen principal, se promueve la siguiente. Respalda la carpeta junto con el `.db`.
- **Recibos**: `receipt_imports` guarda estado, etapa de progreso (`stage`/`progress`/`active_model`), proveedor, fecha, moneda y **tasa congelada** (`exchange_rate_micros`), rutas de las fotos, respuesta cruda, error, **modelo usado y traza de intentos**; `receipt_import_items` guarda name/quantity/costo unitario en USD y el `product_id` definitivo. El análisis corre en segundo plano con barra de progreso y logs por modelo/intento; todo el pipeline es auditable y reintentable.
- **API key de Gemini**: tabla `settings` (clave `gemini_api_key`), **cifrada en reposo** con AES-256-GCM usando la clave maestra local `<data>/master.key` (o `SURGISTOCK_MASTER_KEY` si se define), editable en `/ajustes`, enmascarada al mostrar y excluida de logs. Los valores heredados en texto plano se cifran al arrancar.
- **Respaldos**: `VACUUM INTO` diario + cifrado por bloques con la clave maestra en `<data>/backups/`; retención configurable y descarga manual desde `/respaldo` (Socio).
- **Plantillas**: `html/template` con auto-escape; todas las vistas y formularios funcionan sin JavaScript. `app.js` solo aporta tema, menú, confirmaciones e importaciones.
- **Interfaz**: design system propio con la paleta verde/blanco/gris de referencia (Invenza): sidebar fijo de 260 px, header sticky, tarjetas con iconos, tablas y formularios de 40‑44 px. Tipografía Inter con fallback al sistema (sin CDN), tema claro/oscuro persistido en `localStorage`, sidebar colapsable y menú móvil off-canvas solo con CSS (checkbox), sin dependencias nuevas.
