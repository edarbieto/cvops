The web app's build lands here (`apps/web/dist`) when the API image is built, and is
embedded in the binary. Only this file is committed: a binary built without the web app
serves the API alone (development runs the web app on Vite).
