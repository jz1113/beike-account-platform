import { createApp } from 'vue'
import { installElement } from './plugins/element'
import './styles/index.css'
import './login.css'
import App from './App.vue'

const app = createApp(App)
installElement(app)
app.mount('#app')
