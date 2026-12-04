function! FerretVimTestWait(run, predicate) abort
  let start = reltime()
  while reltimefloat(reltime(start)) < 15
    let record = ferret#runtime#observation(a:run)
    if call(a:predicate, [record])
      return record
    endif
    sleep 10m
  endwhile
  throw 'Timed out observing ' . string(ferret#runtime#observation(a:run))
endfunction

function! FerretVimTestTerminal(run) abort
  return FerretVimTestWait(a:run, {record -> !empty(get(record, 'terminal', {}))}).terminal
endfunction
