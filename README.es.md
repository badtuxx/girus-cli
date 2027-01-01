![GIRUS](girus-logo.png)

**Elige tu idioma / Escolha seu idioma:** [Portugués](README.md) | [Español](README.es.md)

# GIRUS: Plataforma de Laboratorios Interactivos

Versión 0.5.0 Codename: "Maracatu" - Mayo de 2025

## Visión General

GIRUS es una plataforma open-source de laboratorios interactivos que permite la creación, gestión y ejecución de entornos de aprendizaje práctico para tecnologías como Linux, Docker, Kubernetes, Terraform y otras herramientas esenciales para profesionales de DevOps, SRE, Desarrollo y Platform Engineering.

Desarrollada por LINUXtips, GIRUS se diferencia por ejecutarse localmente en la máquina del usuario, eliminando la necesidad de infraestructura en la nube o configuraciones complejas. A través de una CLI intuitiva, los usuarios pueden crear rápidamente entornos aislados y seguros donde practicar y perfeccionar sus habilidades técnicas.

## Principales Características

- **Ejecución Local**: A diferencia de plataformas como Katacoda o Instruqt que funcionan como SaaS, GIRUS se ejecuta directamente en la máquina del usuario mediante contenedores Docker y Kubernetes. Lo mejor de todo: el proyecto es open source y gratuito.
- **Entornos Aislados**: Cada laboratorio se ejecuta en un entorno aislado en Kubernetes, garantizando seguridad y evitando conflictos con el sistema host.
- **Interfaz Intuitiva**: Terminal interactivo con tareas guiadas y validación automática del progreso.
- **Instalación Fácil**: CLI simple que gestiona todo el ciclo de vida de la plataforma (creación, ejecución y eliminación).
- **Actualización Sencilla**: Comando `update` integrado que verifica, descarga e instala nuevas versiones automáticamente.
- **Laboratorios Personalizables**: Sistema de plantillas basado en ConfigMaps de Kubernetes que facilita la creación de nuevos laboratorios.
- **Open Source**: Proyecto completamente abierto a contribuciones de la comunidad.
- **Multilingüe**: la terminal de GIRUS habla portugués, español, inglés, francés y chino simplificado. Cambie con `girus language <idioma>` (`pt`, `es`, `en`, `fr` o `zh`), o use la opción `--lang` o la variable `GIRUS_LANG` para una sola ejecución. Cada laboratorio trae los cinco idiomas en el propio archivo.

## Gestión de Repositorios y Laboratorios

GIRUS implementa un sistema robusto de gestión de repositorios y laboratorios, similar a Helm para Kubernetes. Este sistema permite:

### Actualizar la CLI

- **Verificar y Actualizar a la Última Versión**:
  ```bash
  girus update
  ```
  Este comando comprueba si hay una versión más reciente del GIRUS CLI disponible, la descarga e instala, ofreciendo la opción de recrear el cluster tras la actualización para garantizar compatibilidad.

### Token del clúster

Girus solo abre para quien tiene el clúster. Al crear el clúster, `girus create cluster` sortea un token y lo guarda en un Secret (`girus-api-token`, en el namespace `girus`). Quien alcanza el Secret es quien tiene el kubeconfig del clúster, y la API pasa a responder solo a quien prueba que tiene el token.

El token nunca viaja. Los comandos de `girus` firman cada llamada con él, y el navegador entra con un código de un solo uso:

- **`girus open`**: abre Girus en el navegador, ya autenticado. Con el nombre de un laboratorio, abre directamente en él.
- **`girus open --codigo`**: muestra un código para pegar en la pantalla que pide volver a la terminal. Es el camino para abrir desde otra máquina o en un navegador que no es el predeterminado. El código vale por 5 minutos y una sola vez; hasta que se use, no lo muestre en pantalla compartida.

Lo que el token no cubre:

- Otro usuario de la misma máquina que logre ocupar los puertos 8000 u 8080 en lugar de Girus, por ejemplo cuando Girus no está en línea. Contra eso el token no protege.
- Un laboratorio de terceros malicioso. Ya se ejecuta con privilegios de administrador dentro del clúster, y el token vive allí. Instale solo de fuentes en las que confíe.

Para cambiar el token, recree el clúster. Un clúster creado antes de esta protección sigue funcionando sin ella, y `girus doctor` lo avisa; para activarla, recréelo con `girus delete cluster` y `girus create cluster`. La sesión del navegador vale 7 días; para cerrarla antes, use "Sair deste navegador", al final de la lista de laboratorios.

### Acceso por la red

Por defecto, GIRUS solo acepta conexiones de la propia máquina (`localhost`), porque la API da acceso a pods privilegiados. Para exponerlo en otra dirección, por ejemplo en una VM de una red de confianza, defina la IP y permita el origen en el backend:

```bash
GIRUS_BIND_ADDRESS=192.168.0.10 girus create cluster
kubectl set env -n girus deployment/girus-backend GIRUS_ALLOWED_ORIGINS=http://192.168.0.10:8000
```

En la otra máquina, abra `http://192.168.0.10:8000` y pegue el código mostrado por `girus open --codigo`, ejecutado donde está el clúster. El acceso es por HTTP, sin cifrado: el código, la sesión y todo lo que escriba pasan abiertos por la red, así que exponga Girus solo en una red en la que confíe.

### Repositorios

- **Agregar Repositorios**:
  ```bash
  girus repo add linuxtips https://raw.githubusercontent.com/badtuxx/girus-labs/main
  ```
- **Listar Repositorios**:
  ```bash
  girus repo list
  ```
- **Eliminar Repositorios**:
  ```bash
  girus repo remove linuxtips
  ```
- **Actualizar Repositorios**:
  ```bash
  girus repo update linuxtips https://raw.githubusercontent.com/badtuxx/girus-labs/main
  ```

### Soporte para Repositorios Locales (file://)

GIRUS también admite repositorios locales usando el prefijo `file://`. Esto es útil para probar laboratorios o desarrollar repositorios sin necesidad de publicarlos en un servidor remoto.

#### Ejemplo de uso:

```bash
# Agregando un repositorio local
./girus repo add mi-local file:///ruta/absoluta/a/tu-repo
```

## Laboratorios

- **Listar Laboratorios Disponibles**:
  ```bash
  girus lab list
  ```
- **Instalar Laboratorio**:
  ```bash
  girus lab install linuxtips linux-basics
  ```
- **Buscar Laboratorios**:
  ```bash
  girus lab search docker
  ```

## Proyecto práctico: el primer capítulo de Docker

Además de los laboratorios, puedes hacer en tu máquina el primer capítulo de Docker del proyecto práctico de los entrenamientos de LINUXtips, sin cuenta y sin login. Está en [linuxtips/giropops-status-docker](https://github.com/linuxtips/giropops-status-docker). Recibes una aplicación lista, escribes el `Dockerfile` y lo compruebas con Girus 1.0.1 o más reciente:

```bash
git clone https://github.com/linuxtips/giropops-status-docker.git
cd giropops-status-docker
girus mesa install -f giropops-status.yaml
cd fase-3-cap-01
girus mesa verify
```

La primera vez `verify` no aprueba, porque el `Dockerfile` es tu parte. La guía está en [portugués](https://github.com/linuxtips/giropops-status-docker/blob/main/fase-3-cap-01/ROTEIRO.md) y en [inglés](https://github.com/linuxtips/giropops-status-docker/blob/main/fase-3-cap-01/ROTEIRO.en.md), y los mensajes de los checks están en portugués.

El resultado es un ensayo: nada del proyecto se envía, y quien aprueba un capítulo es MESA, la plataforma de los entrenamientos de LINUXtips.

## Instalación

### Usando el script de instalación

```bash
curl -fsSL https://girus.linuxtips.io | bash
```

### Usando el Makefile

Clona el repositorio y ejecuta `make <comando>`.

### Compilación y Instalación

* **`make build`** (o simplemente `make`): Compila el binario `girus` para tu sistema operativo actual y lo coloca en el directorio `dist/`.
* **`make install`**: Compila el binario (si aún no está compilado) y lo mueve a `/usr/local/bin/girus`, requiriendo permisos de superusuario (`sudo`).
* **`make clean`**: Elimina el directorio `dist/` y todos los archivos generados de build.
* **`make release`**: Compila el binario `girus` para múltiples plataformas (Linux, macOS, Windows - amd64 y arm64) y los coloca en `dist/`.

### Versionamiento

GIRUS CLI utiliza versionamiento dinámico basado en etiquetas git. Puedes verificar la versión actual ejecutando:

```bash
./girus version
```

## Contribuyendo con Labs

1. Crea un nuevo directorio en `labs/<nombre-del-lab>`.
2. Agrega un archivo `lab.yaml` con la estructura del lab.
3. Actualiza `index.yaml` con la información del nuevo lab.
4. Envía un Pull Request.

## Contribución y comunidad

GIRUS es un proyecto de código abierto que depende de las contribuciones de la comunidad para crecer. Hay varias maneras de contribuir:

### Desarrollo
- Corrección de bugs y mejoras del código fuente
- Implementación de nuevas funcionalidades
- Optimización del rendimiento
- Pruebas y garantía de calidad

### Creación de contenido
- Desarrollo de nuevos templates de laboratorio
- Traducción de contenidos a otros idiomas
- Elaboración de tutoriales y documentación

### Divulgación
- Compartiendo el proyecto en las redes sociales
- Presentaciones en eventos y congresos
- Artículos sobre el uso y beneficios de la plataforma

### Proceso de contribución
1. Fork el repositorio en [GitHub](https://github.com/badtuxx/girus)
2. Crea una branch para tu feature (`git checkout -b feature/nueva-funcionalidad`)
3. Realice sus cambios y commit (`git commit -m 'Añade nueva funcionalidad'`)
4. Push a la branch (`git push origin feature/nueva-funcionalidad`)
5. Crear un Pull Request

## Soporte y Contacto

* **GitHub Issues**: [github.com/badtuxx/girus-cli/issues](https://github.com/badtuxx/girus-cli/issues)
* **GitHub Discussions**: [github.com/badtuxx/girus-cli/discussions](https://github.com/badtuxx/girus-cli/discussions)
* **Discord de la Comunidad**: [discord.gg/linuxtips](https://discord.gg/linuxtips)

## Licencia

Este proyecto se distribuye bajo la licencia GPL-3.0. Consulta el archivo [LICENSE](LICENSE) para más detalles.
