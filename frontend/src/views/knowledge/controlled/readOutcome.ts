export function isVisibilityRefusal(status?:number) {
 return status===403||status===404
}
export function controlledReadError(status?:number) {
 if(isVisibilityRefusal(status))return 'readDenied'
 return status===409?'oldSource':'unavailable'
}
