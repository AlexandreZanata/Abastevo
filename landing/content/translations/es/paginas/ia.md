---
title: Cómo conectar tu chat de IA con Abastevo
headline: Precios de combustible en tu chat de IA
description: Consulta el promedio de la ANP por estado de Brasil y prepara un presupuesto en litros. Conoce los permisos y revisa el archivo antes de descargarlo.
slug: ia
schemaType: WebPage
datePublished: 2026-12-28
dateModified: 2026-12-28
translationOf: /ia/
sourceRevision: 2026-12-28
translationStatus: reviewed
reviewedBy: AI review (Codex)
reviewedAt: 2026-12-28
---

## Antes de conectar

**Las conexiones con cuentas reales aún no se han verificado.** Probamos el flujo en un entorno local con cuentas y precios ficticios. La demostración de arriba funciona en este navegador y no envía mensajes. Antes de empezar, pide al responsable de la instalación la dirección del panel y comprueba si tu chat está registrado.

En una instalación configurada necesitas una cuenta de Abastevo con clave, un navegador actualizado y un chat que admita servidores MCP remotos con OAuth. MCP permite al chat usar herramientas. OAuth permite conceder acceso temporal. Abastevo no pide una clave de API de IA. El chat puede requerir un plan o la autorización de un administrador.

## Cómo autorizar

1. Abre el panel de asistentes en una pestaña aparte. Ingresa la clave de tu cuenta **solo en Abastevo**. En **Conectar um chat**, comprueba que el cliente esté en la lista y copia la dirección del servidor que termina en `/mcp` y el identificador público.
2. En el chat, añade una integración MCP por HTTP con esa dirección. Elige OAuth. Si se exige un secreto o el cliente no aparece, detente. El responsable de la instalación debe configurar ese acceso por separado.
3. En la ventana de Abastevo, verifica el nombre del cliente y la dirección de retorno. Si no iniciaste la solicitud, elige **Recusar**.
4. Para consultar, autoriza solo `prices.read`. Para preparar también un archivo, solicita `budget.prepare` junto con la consulta y marca la opción adicional. Al principio está desmarcada.
5. Elige **Autorizar** y vuelve a la conversación. El acceso termina en un máximo de 10 minutos desde el inicio de sesión en Abastevo.

## Qué preguntar

**Consultar precios**

> ¿Cuál fue el precio promedio de la gasolina común en SP en la última encuesta de la ANP? Incluye el período y el tamaño de la muestra.

La herramienta `anp_weekly_price` consulta un estado de Brasil o el Distrito Federal y un combustible por vez. Admite gasolina común, etanol, diésel S10 o diésel S500. El promedio semanal representa la muestra. El precio en la estación puede variar. La consulta excluye los precios de la comunidad.

**Preparar un presupuesto**

> Prepara un presupuesto mensual para 80 litros de gasolina común en SP. Deja el archivo para que lo revise.

La herramienta `prepare_fuel_budget` admite de 1 a 1000 litros enteros. Con un promedio ficticio de R$ 6,29 por litro, 80 litros costarían R$ 503,20. El cálculo usa el promedio sin redondear y solo redondea el total a centavos.

## Revisar y descargar

Abre **Orçamentos** en el panel de Abastevo. Si es necesario, vuelve a entrar con la misma cuenta y elige **Atualizar**. Revisa el chat, la semana, el estado, el combustible, los litros y el total.

- **Confirmar e baixar CSV** genera la hoja de cálculo una sola vez con la muestra, el promedio, el volumen y el total en centavos. Solo tú recibes el archivo. Para obtener el promedio en reales por litro, divide el numerador por el denominador y después por 1000.
- **Recusar** descarta la solicitud. Responder «sí» en el chat no confirma nada. El presupuesto no realiza compras, pagos ni publicaciones.

**Consultar la decisión**

> ¿Ya está confirmado mi presupuesto de 80 litros?

Con el recibo de la solicitud, el mismo chat puede usar `fuel_budget_status` para consultar si la revisión está pendiente, confirmada o rechazada. El chat recibe la decisión. El recibo no permite aprobar ni descargar el archivo. Caduca al finalizar la conexión. Evita compartirlo.

## Compatibilidad por cliente

**Qué probamos con software oficial.** En un entorno aislado, los adaptadores de [OpenAI Agents](https://openai.github.io/openai-agents-js/guides/mcp/), [Anthropic](https://platform.claude.com/docs/en/agents-and-tools/mcp-connector) y [Google Gen AI](https://googleapis.github.io/js-genai/) consultaron precios ficticios, prepararon presupuestos y verificaron decisiones. Usamos clientes MCP de 2025 y 2026. No se envió ningún mensaje a un modelo.

El panel está en portugués. Comprueba las opciones de tu cuenta antes de intentar conectarte.

- **[ChatGPT](https://developers.openai.com/plugins/build/auth)**. Si la configuración ofrece OAuth con un cliente público predefinido, elige esa opción. Comprueba que la dirección de retorno que muestra ChatGPT coincida exactamente con la de **Conectar um chat**. Puede variar según la integración.
- **[Claude](https://support.claude.com/en/articles/11175166-get-started-with-custom-connectors-using-remote-mcp)**. En un conector personalizado, elige OAuth y **Your own OAuth client**. Usa el identificador registrado. Si el cliente es público, deja vacío el campo del secreto. Si tu organización gestiona los conectores, pide autorización al administrador.
- **[Gemini Apps](https://support.google.com/gemini/answer/17209137)**. Google describe aplicaciones personalizadas para adultos en Estados Unidos que usan el inglés, una cuenta personal y el historial activado. La disponibilidad en Brasil sigue sin confirmarse. Si aparece la opción, el responsable debe comprobar el retorno y el método de autenticación en [Google Connected Apps](https://developers.google.com/connected-apps/mcp/oauth) antes de registrar el cliente.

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

Comprueba la cuenta y el permiso adicional. Actualiza el panel. Solo se admite una solicitud pendiente por conexión. Se rechazan las solicitudes repetidas. Si se reinicia el servicio, vuelve a conectar el chat y haz otra solicitud.

### Falló la copia o la conexión

Si **Copiar endereço** o **Copiar identificador** no funciona, selecciona y copia el texto público manualmente. Si falla la lista, elige **Recarregar lista**. Tras una interrupción al confirmar, revisa las descargas antes de repetir la solicitud. La confirmación no genera una segunda copia.
