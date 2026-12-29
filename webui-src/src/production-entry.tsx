import {createRoot} from "react-dom/client";
import {App} from "./App";
import {JI2Api} from "./ji2-api";
createRoot(document.getElementById("root")!).render(<App api={new JI2Api()}/>);

