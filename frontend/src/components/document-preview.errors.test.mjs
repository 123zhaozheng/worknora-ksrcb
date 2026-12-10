import assert from 'node:assert/strict'
import { readFileSync } from 'node:fs'
import test from 'node:test'
import vm from 'node:vm'
import ts from 'typescript'

test('renderer mount failure becomes a visible preview error instead of a blank page', () => {
  const source = readFileSync(new URL('./document-preview.vue', import.meta.url), 'utf8')
  const hook = source.slice(source.indexOf('onErrorCaptured((err)'), source.indexOf("const previewType ="))
  assert.ok(hook.startsWith('onErrorCaptured('))
  const error = { value: '' }, loading = { value: true }
  let handler
  vm.runInNewContext(hook, {
    onErrorCaptured: callback => { handler = callback }, error, loading, props:{ readerMode:false },
    t: key => key, console: { error() {} },
  })
  assert.equal(handler(new TypeError('Cannot read properties of null')), false)
  assert.equal(error.value, 'preview.loadFailed')
  assert.equal(loading.value, false)
})

test('reader PDF errors take the permission-aware fallback instead of the generic blank/error state', () => {
  const source = readFileSync(new URL('./document-preview.vue',import.meta.url),'utf8')
  const hook = source.slice(source.indexOf('onErrorCaptured((err)'),source.indexOf('const previewType ='))
  let handler, falls=0
  vm.runInNewContext(hook,{ onErrorCaptured:fn=>{handler=fn},props:{readerMode:true},pdfData:{value:new ArrayBuffer(8)},onReaderPdfError:()=>{falls++} })
  assert.equal(handler(new Error('PDF renderer unavailable')),false)
  assert.equal(falls,1)
})

test('PDF renderer failure reuses native bytes only with download permission and a real browser PDF viewer', () => {
  const source = readFileSync(new URL('./document-preview.vue',import.meta.url),'utf8')
  const start=source.indexOf('function onReaderPdfError()'), end=source.indexOf('\n}',start)+2
  assert.ok(start>=0 && end>start)
  const fn=ts.transpile(source.slice(start,end))
  for (const [permitted,plugin] of [[false,false],[false,true],[true,false],[true,true]]) {
    const events=[],blobUrl={value:''},original=new ArrayBuffer(4),pdfData={value:original}
    const context={props:{readerMode:true,allowNativePdfFallback:permitted},navigator:{pdfViewerEnabled:plugin},pdfData,blobUrl,
      emit:event=>events.push(event),URL:{createObjectURL:()=> 'blob:authorized-original'},Blob}
    vm.runInNewContext(fn+';onReaderPdfError()',context)
    assert.equal(blobUrl.value,permitted&&plugin?'blob:authorized-original':'')
    assert.deepEqual(events,permitted&&plugin?[]:['parsedFallback'])
  }
})
