---
title: Cómo conectar tu chat de IA con Abastevo
headline: Precios de la ANP en tu chat
description: Conexiones en prueba. Solo se verificó la consulta de precios de la ANP en ChatGPT, con una cuenta de prueba. Gemini y Claude aún no están abiertos al público.
slug: ia
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-29
translationOf: /ia/
sourceRevision: 2026-12-29
translationStatus: reviewed
reviewedBy: AI review (Codex)
reviewedAt: 2026-12-29
---

## Antes de conectar

**¿Ya ingresas con Google?** El panel sigue pidiendo tu clave de Abastevo. En Android, abre **Perfil**, toca **Gerenciar conta** (Gestionar cuenta) y busca **Chave da sua conta** (Tu clave de la cuenta). Toca el icono del ojo (**Mostrar**) y desbloquea el dispositivo cuando te lo pida. Si la clave no está guardada en este dispositivo, usa la copia que guardaste para esa misma cuenta.

La ventana de autorización pide la clave de tu cuenta Abastevo. Escríbela solo en **https://www.abastevo.com.br**. Nunca la envíes por el chat. No necesitas proporcionar tu contraseña de Google ni una clave de API del proveedor de IA.

## Cómo autorizar

1. En ChatGPT, abre **Plugins**, selecciona **Abastevo** y pulsa **Connect** en la ficha de la aplicación. Si no ves esa opción, comprueba si tu cuenta tiene acceso a la integración. Para Gemini y Claude, sigue los pasos específicos de arriba.
2. En la ventana de Abastevo, comprueba el dominio e inicia sesión. Verifica el nombre del chat y la dirección de retorno. Si no iniciaste la solicitud, selecciona **Recusar** (Rechazar).
3. Para consultar precios, mantén solo `prices.read`. Si también quieres preparar un presupuesto, marca el permiso adicional `budget.prepare` si el chat lo solicita. Por defecto está desmarcado.
4. Selecciona **Autorizar** y vuelve a la conversación. El acceso termina en un máximo de 10 minutos desde el inicio de sesión en Abastevo.

**¿Solo ves la consulta de precios?** En ChatGPT, incluso después de usar **Connect**, **Refresh tools** en **Settings** o **Reconnect**, el acceso puede seguir limitado a los precios. En la ventana de Abastevo, busca **Permitir também que o chat prepare orçamentos para minha revisão** (permitir que el chat prepare presupuestos para mi revisión, `budget.prepare`). Decir «sí» en el chat no habilita los presupuestos.

Si no aparece la opción, pide solo una estimación en el chat.

> Usa el promedio publicado por la ANP para estimar el gasto de 80 litros de gasolina común en SP. Muestra el cálculo aquí, sin guardar una solicitud en Abastevo ni generar un CSV.

## Qué preguntar

**Consultar precios**

> ¿Cuál fue el precio promedio de la gasolina común en SP en la última encuesta de la ANP? Incluye el período y el tamaño de la muestra.

La herramienta `anp_weekly_price` consulta un estado de Brasil o el Distrito Federal y un combustible por vez. Admite gasolina común, etanol, diésel S10 o diésel S500. El promedio semanal representa la muestra. El precio en la estación puede variar. La consulta excluye los precios de la comunidad.

**Preparar un presupuesto con el permiso adicional**

> Prepara un presupuesto mensual para 80 litros de gasolina común en SP. Deja el archivo para que lo revise.

La herramienta `prepare_fuel_budget` admite de 1 a 1000 litros enteros. Con un promedio ficticio de R$ 6,29 por litro, 80 litros costarían R$ 503,20. El cálculo usa el promedio sin redondear y solo redondea el total a centavos.

**Estimar el gasto en combustible de una flota**

> Mi flota realiza 900 viajes al mes en SP, de 120 km cada uno, con un rendimiento medio de 3 km/L. Estima el gasto en diésel S10.

Cuando está disponible en tu conexión, la herramienta `prepare_fleet_budget` usa el promedio semanal de la ANP para el estado y el combustible (`DIESEL_S10` en este ejemplo). Indica la distancia total de cada viaje, incluida la vuelta cuando corresponda, y el número de viajes de toda la flota. El ejemplo suma 108.000 km y 36.000 litros al mes. La estimación excluye peajes, salarios, flete y tasas. Evita enviar matrículas o recorridos.

## Revisar y descargar

Abre **Orçamentos** en el panel de Abastevo. Si es necesario, vuelve a entrar con la misma cuenta y elige **Atualizar**. Revisa el chat, la semana, el estado, el combustible, los litros y el total. Para una flota, revisa también la distancia, el número de viajes y el rendimiento.

- **Confirmar e baixar CSV** genera la hoja de cálculo una sola vez con la muestra, el promedio, el volumen y el total en centavos. Solo tú recibes el archivo. Para obtener el promedio en reales por litro, divide el numerador por el denominador y después por 1000.
- **Recusar** descarta la solicitud. Responder «sí» en el chat no confirma nada. El presupuesto no realiza compras, pagos ni publicaciones.

**Consultar la decisión**

> ¿Ya está confirmado mi presupuesto de 80 litros?

Con el recibo de la solicitud, el mismo chat puede usar `fuel_budget_status` para consultar si la revisión está pendiente, confirmada o rechazada. El chat recibe la decisión. El recibo no permite aprobar ni descargar el archivo. Caduca al finalizar la conexión. Evita compartirlo.

## Compatibilidad por cliente

**Prueba técnica por separado.** En un entorno aislado, los adaptadores de [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) y [Google Gen AI](https://googleapis.github.io/js-genai/) consultaron precios ficticios, prepararon presupuestos y verificaron decisiones. Esta prueba utilizó clientes MCP de 2025 y 2026 sin enviar mensajes a un modelo.

El panel está en portugués. MCP permite al chat usar herramientas. OAuth concede acceso temporal. La disponibilidad depende de tu cuenta y organización.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. Solo se verificó la consulta de precios, en una cuenta de prueba, junto con la conexión y la revocación del acceso. Preparar presupuestos desde ChatGPT aún no se ha verificado. La presencia del complemento en otras cuentas depende de su configuración.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. La aplicación personalizada con OAuth es privada del titular. La configuración en [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) requiere comprobar la dirección de retorno. El registro privado no da acceso a otras personas.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. En la organización que revisamos, solo el propietario podía añadir el conector. Si configura **Your own OAuth client**, debe usar el identificador registrado y dejar el secreto en blanco para un cliente público.

Para configurar un cliente compartido, consulta **Conectar um chat** (Conectar un chat) en el panel. Usa la dirección que termina en `/mcp` y el identificador público solo si el cliente está registrado. Los clientes privados reciben instrucciones por separado.

**En la terminal.** [Claude Code](https://code.claude.com/docs/en/mcp) y [Gemini CLI](https://geminicli.com/docs/tools/mcp-server/) son clientes distintos de las aplicaciones anteriores. Comprueba la dirección de retorno registrada para cada uno. Si el retorno es local, usa el puerto fijo del registro.

## Configuración técnica

El responsable de la instalación debe habilitar el servicio y la consulta de precios, configurar HTTPS y registrar previamente cada cliente con su dirección de retorno exacta. Los clientes confidenciales requieren una configuración aparte entre el operador y el proveedor. Nunca ingreses un secreto en el panel ni en la conversación. El servidor usa [MCP por HTTP](https://modelcontextprotocol.io/specification/2025-11-25/basic/transports) versión `2025-11-25` o con [descubrimiento por solicitud](https://modelcontextprotocol.io/specification/2026-07-28/basic/lifecycle) en la versión `2026-07-28` en `/mcp`. Consulta los metadatos en `/.well-known/oauth-protected-resource/mcp` y `/.well-known/oauth-authorization-server`.

Usa el flujo de código de autorización con PKCE `S256`, un valor de `state` único y la dirección completa del recurso en `resource` en ambos pasos. Valida `state` y el emisor `iss` al volver. Canjea el código una sola vez en un máximo de 60 segundos. El token solo sirve para ese recurso. Se requiere autenticación para listar las herramientas. No hay registro dinámico ni renovación automática. Cuando caduque el acceso, autoriza una nueva conexión.

## Privacidad y revocación

El chat recibe los resultados de las herramientas, incluidos los valores del presupuesto. El proveedor puede guardar la conversación según sus políticas. Nunca envíes claves, códigos de acceso, documentos, matrículas ni ubicaciones precisas. Las herramientas no leen tu perfil, empresas ni historial personal.

En **Conexões**, elige el chat y **Revogar acesso**. Se descartan las solicitudes abiertas de esa conexión. La revocación no borra los mensajes anteriores ni los archivos descargados. Cerrar la pestaña o salir de otra sesión no sustituye la revocación.

## Preguntas y errores

### No se abre la conexión

Verifica la dirección y el identificador del cliente. Si la autorización caducó o el código ya se usó, inicia otra conexión. Si hay demasiados intentos, espera un minuto.

### No hay resultados para el estado

Puede faltar una muestra publicada del combustible o la fuente puede estar fuera de servicio. La ausencia de precio no significa cero.

### No veo el presupuesto

Si la conexión solo permite consultar precios, no hay ninguna solicitud que revisar. Si concediste el permiso adicional, comprueba la cuenta y actualiza el panel. Solo se admite una solicitud pendiente por conexión. Se rechazan las solicitudes repetidas. Si se reinicia el servicio, vuelve a conectar el chat y haz otra solicitud.

### Falló la copia o la conexión

Si **Copiar endereço** o **Copiar identificador** no funciona, selecciona y copia el texto público manualmente. Si falla la lista, elige **Recarregar lista**. Tras una interrupción al confirmar, revisa las descargas antes de repetir la solicitud. La confirmación no genera una segunda copia.
