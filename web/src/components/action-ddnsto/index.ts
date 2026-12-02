import { createApp, Plugin } from 'vue'
import compnonet from "./index.vue"
declare type ActionDnsto = (props?: {
    url: string
    view?: string
    onClosed?: () => void
}) => {
    Close: () => void
}
const Action: ActionDnsto = (props) => {
    const el = document.createElement("div")
    document.body.appendChild(el)
    const vm = createApp(compnonet, {
        ...props,
        Close: () => {
            Close()
        },
    })
    vm.mount(el)
    let closed = false
    const Close = () => {
        if (closed) return
        closed = true
        vm.unmount()
        el.remove()
        props?.onClosed?.()
    }
    return {
        Close
    }
}
export default Action
