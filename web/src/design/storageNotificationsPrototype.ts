// DESIGN ONLY: session state, no credentials or network delivery.
import {reactive} from 'vue'
export const notice=reactive({channel:{enabled:false,destination:'',hasSecret:false},deliveries:[] as {id:number;state:string;attempts:number;at:string}[]})
