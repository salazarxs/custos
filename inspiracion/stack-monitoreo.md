# Stack de monitoreo

Tres herramientas de código abierto que, en conjunto, responden las preguntas esenciales de un servidor local: ¿mis servicios están arriba?, ¿cómo está el servidor? y ¿qué está pasando dentro de mis contenedores?

---

## Uptime Kuma

**Rol:** monitoreo de disponibilidad y sistema de alertas.

Consulta periódicamente tus servicios desde afuera, como lo haría un usuario, y registra si responden o no. Es la herramienta que te avisa cuando algo se cae.

**Qué puede hacer**
- Tipos de monitor: HTTP/HTTPS (con validación de código de estado o de palabras clave en la respuesta), TCP, ping, DNS, puertos, estado de contenedores Docker, entre otros.
- Alertas por múltiples canales: Telegram, Discord, Slack, email, ntfy, webhooks y muchos más.
- Historial de disponibilidad (porcentaje de uptime) y tiempos de respuesta por servicio.
- Monitoreo de caducidad de certificados SSL.
- Páginas de estado públicas o privadas para mostrar el estado de tus servicios.
- Ventanas de mantenimiento, para no recibir alertas durante trabajos planificados.

**Qué no cubre:** no te dice *por qué* falló algo ni cuánto consume el servidor. Solo detecta que dejó de responder.

---

## Beszel (hub + agente)

**Rol:** métricas de recursos del servidor y de cada contenedor.

Funciona con dos piezas: el **agente**, que recolecta datos en el servidor, y el **hub**, que los almacena y los muestra en una interfaz web. Es liviano y de configuración simple.

**Qué puede hacer**
- Métricas del host: CPU, memoria, uso de disco, ancho de banda de red, temperaturas y carga del sistema.
- Métricas por contenedor Docker: consumo de CPU, memoria y red de cada uno.
- Historial para ver tendencias y detectar picos o fugas de memoria.
- Alertas configurables por umbral (por ejemplo, disco al 90 % o CPU sostenida alta).
- Soporte para varios servidores desde un único hub, por si agregas más máquinas.

**Qué no cubre:** no revisa si tus aplicaciones responden correctamente ni lee tus logs. Tampoco informa la salud física de los discos (SMART).

---

## Dozzle

**Rol:** visor de logs de contenedores en tiempo real.

Es la herramienta de diagnóstico: cuando Kuma o Beszel te indican que algo anda mal, Dozzle te muestra qué está ocurriendo dentro del contenedor, sin entrar por SSH.

**Qué puede hacer**
- Transmisión en vivo de los logs de cualquier contenedor desde el navegador.
- Búsqueda y filtrado de texto, y soporte de expresiones regulares.
- Vista simultánea de varios contenedores.
- Resaltado automático de niveles de log (error, advertencia, información) y formato JSON legible.
- Consulta básica de estadísticas por contenedor.

**Qué no cubre:** no almacena logs de forma persistente. Solo muestra lo que Docker conserva, así que no sirve como archivo histórico ni para auditoría. Para eso necesitarías una solución de centralización de logs (como Loki).

---

## Cómo se complementan

| Pregunta | Herramienta |
|---|---|
| ¿Mi servicio está funcionando y me avisan si cae? | Uptime Kuma |
| ¿Cuántos recursos consume el servidor y cada contenedor? | Beszel |
| ¿Qué está pasando dentro de este contenedor? | Dozzle |

## Limitaciones del conjunto

- **Punto ciego del servidor completo:** al correr todo en la misma máquina, si el servidor se apaga nadie avisa. Se resuelve con un segundo Uptime Kuma en otro equipo (por ejemplo, una Raspberry Pi) que vigile el servidor principal.
- **Sin salud física de discos:** para eso existe Scrutiny (lectura SMART), que no está incluido en este stack.
- **Sin historial de logs a largo plazo:** Dozzle muestra logs en vivo, no los archiva.
