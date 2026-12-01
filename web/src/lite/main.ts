import {createApp} from 'vue'
import SystemPage from './SystemPage.vue'
import '../style/root.scss'
import {initializeTheme} from '../utils/theme'

initializeTheme()
createApp(SystemPage).mount('#app')
