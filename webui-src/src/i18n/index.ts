export function tr(source:string,...args:(string|number|null|undefined)[]):string{return source.replace(/\{(\d+)\}/g,(_,i)=>String(args[Number(i)]??"")).split("##")[0]}
