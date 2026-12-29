import {createRoot} from "react-dom/client";
import {App} from "./App";
import {MockApi,previewRates} from "./ji2-mock";
createRoot(document.getElementById("root")!).render(<App api={new MockApi()} preview initialRates={previewRates}/>);

