import {defineConfig, type Plugin} from 'vite'
import react from '@vitejs/plugin-react'

// Library files and thumbnails are served by the app itself (fileHandler in
// app.go). While developing, Wails asks this server first and only goes to
// the app when the answer is "not found", so say that instead of sending
// the start page.
const appFiles: Plugin = {
  name: 'openclose-app-files',
  configureServer(server) {
    server.middlewares.use((req, res, next) => {
      if (req.url && /^\/(files|thumbs)\//.test(req.url)) {
        res.statusCode = 404
        res.end()
        return
      }
      next()
    })
  },
}

// https://vitejs.dev/config/
export default defineConfig({
  plugins: [react(), appFiles]
})
