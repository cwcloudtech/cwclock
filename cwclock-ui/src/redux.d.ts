import "react-redux";

// This app's Redux store is still untyped (plain JS reducers migrated to TS
// without state typing). Augmenting react-redux's DefaultRootState with an
// index signature keeps every `useSelector((state: any) => state.slice)` call
// compiling as `any` instead of erroring on an empty DefaultRootState, without
// having to annotate each call site. Replace this with a real RootState type
// (e.g. ReturnType<typeof store.getState>) when the store is fully typed.
declare module "react-redux" {
  interface DefaultRootState {
    [key: string]: any;
  }
}
