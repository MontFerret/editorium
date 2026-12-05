let s:sessions = {}
let s:source = 0
let s:nodes = {}
let s:serial = 0

function! s:Position(f) abort
  return {'path':a:f.source.path,'line':a:f.line-1,'column':a:f.column-1}
endfunction

function! s:Cursor(r, instruction) abort
  let window = win_id2win(a:r.window)
  if window == 0 | throw 'Debugger source window is missing' | endif
  let buffer = winbufnr(window)
  let pos = getcurpos(a:r.window)
  if a:instruction
    let signs = sign_getplaced(buffer, {'group': 'FerretDebug' . a:r.id})[0].signs
    if len(signs) != 1 || signs[0].lnum != pos[1] || signs[0].name !=# 'FerretDebugPosition'
      throw 'Suspended source cursor and execution sign disagree: ' . string(signs) . ' / ' . string(pos)
    endif
  endif
  return extend(FerretVimPoint(buffer, pos[1], pos[2]), {'path': getbufinfo(buffer)[0].name})
endfunction

function! FerretVimDebugDrain(Emit) abort
  for [key, item] in items(s:sessions)
    let r=item.session
    if !empty(r.stop) && r.generation>item.generation
      let item.generation=r.generation
      let verified=0
      for bindings in values(r.bindings)
        for bp in values(bindings)
          if get(bp,'verified',0) && index(type(r.stop.hit)==v:t_list ? r.stop.hit : [],get(bp,'id',-1))>=0 | let verified=1 | endif
        endfor
      endfor
      call a:Emit('stopped',key,{'frame':string(r.frame),'generation':r.generation,'reason':r.stop.reason,
            \ 'verified':verified ? v:true : v:false,'position':s:Cursor(r,1)})
    endif
    if !empty(r.terminal) && !item.closed
      let item.closed=1
      call a:Emit('terminated',key,r.terminal)
      call a:Emit('adapterExit',key,r.terminal)
    endif
  endfor
endfunction

function! s:Source() abort
  let win=bufwinid(s:source)
  if win>0 | call win_gotoid(win) | else | execute 'buffer ' . s:source | endif
endfunction

function! s:Rendered(view, node) abort
  let rows=get(b:,'ferret_debug_rows',[])
  for i in range(len(rows))
    if get(rows[i],'node',{}) is a:node && !has_key(rows[i],'page') && rows[i].label==#getline(i+1)
      return i+1
    endif
  endfor
  return 0
endfunction

function! s:Observe(r,view,node) abort
  if !s:Rendered(a:view,a:node) | throw 'Debugger node is absent from its scratch buffer' | endif
  let v=a:node.raw
  let s:serial+=1
  let handle=string(s:serial)
  let s:nodes[handle]={'r':a:r,'generation':a:r.generation,'frame':a:r.frame,'view':a:view,'node':a:node}
  let kind=get(get(v,'presentationHint',{}),'kind','')!=#'virtual' ? 'value' : v.name =~# '…]$' ? 'continuation' : v.name =~# '^\[' ? 'range' : 'group'
  return {'handle':handle,'name':v.name,'kind':kind,'native':v:true,'display':get(v,'value',v:null),
        \ 'type':get(v,'type',v:null),'expandable':get(v,'variablesReference',0)>0 ? v:true : v:false,
        \ 'indexed':get(v,'indexedVariables',v:null),'named':get(v,'namedVariables',v:null)}
endfunction

function! s:Target(r,handle) abort
  let item=get(s:nodes,a:handle,{})
  if empty(item) || item.r isnot a:r || item.generation!=a:r.generation || item.frame!=a:r.frame
    throw 'Expired debugger node ' . a:handle
  endif
  call ferret#debug#view(item.view)
  if !s:Rendered(item.view,item.node) | throw 'Expired debugger node ' . a:handle | endif
  return item
endfunction

function! s:Gesture(node,offset) abort
  for i in range(len(b:ferret_debug_rows))
    let row=b:ferret_debug_rows[i]
    if get(row,'node',{}) is a:node && (a:offset<0 ? !has_key(row,'page') : get(row,'page',-1)==a:offset)
      call cursor(i+1,1)
      execute "normal \<CR>"
      return
    endif
  endfor
  throw 'Missing debugger tree gesture at ' . a:offset
endfunction

function! s:Expand(r,item,offset) abort
  let node=a:item.node
  if !node.open || a:offset>0
    call s:Gesture(node,a:offset>0 ? a:offset : -1)
    call FerretVimDebugWait({-> !node.loading}, 'variable page')
  endif
  let rows=map(copy(node.children),{_,n -> s:Observe(a:r,a:item.view,n)})
  let next=''
  for row in rows | if row.kind==#'continuation' | let next=row.handle | endif | endfor
  let request=get(node,'request',{})
  return {'rows':rows,'next':next,'error':node.error,'requests':empty(request)?[]:[request]}
endfunction

function! s:Scope(r,name) abort
  FerretVariables
  call FerretVimDebugWait({-> !empty(get(a:r.trees,'variables',[]))},'displayed scopes')
  for node in a:r.trees.variables
    if node.raw.name==#a:name | return s:Expand(a:r,{'node':node,'view':'variables'},0).rows | endif
  endfor
  throw 'Missing scope ' . a:name
endfunction

function! FerretVimDebugDrive(method,p,Emit) abort
  let m=a:method
  let p=type(a:p)==v:t_dict ? a:p : {}
  if m==#'open'
    execute 'edit ' . fnameescape(p.path)
    let s:source=bufnr()
    return {'path':expand('%:p'),'workspace':$EDITORIUM_WORKSPACE}
  endif
  if m==#'breakpoint' || m==#'debug.breakpoints'
    call s:Source()
    FerretClearBreakpoints
    for loc in get(p,'lines',[get(p,'line',0)])
      call cursor(loc+1,1)
      FerretBreakpoint
    endfor
    if get(p,'live',0)
      let live=filter(values(s:sessions),{_,v -> !v.closed})[0].session
      let path=ferret#breakpoint#path(bufname(s:source))
      call FerretVimDebugWait({-> get(get(get(live.bindings,path,{}),p.lines[0]+1,{}),'verified',0)},'live breakpoint confirmation')
    endif
    return {}
  endif
  if m==#'launch' || m==#'debug.launch'
    if has_key(p,'path') | execute 'edit ' . fnameescape(p.path) | let s:source=bufnr() | endif
    call s:Source()
    let b:ferret_run={'parameters':get(p,'parameters',v:null) is v:null ? {} : p.parameters}
    let id=ferret#debug#launch(0)
    let r=ferret#debug#session(id)
    call FerretVimDebugWait({-> r.frame || !empty(r.terminal)}, 'debug launch')
    if get(p,'probe',0) | return {'outcome':r.state,'diagnostic':get(r.terminal,'diagnostic','')} | endif
    if !empty(r.terminal) | throw 'Debug launch failed: ' . string(r.terminal) | endif
    let s:sessions[id]={'session':r,'generation':0,'closed':0}
    call FerretVimDebugDrain(a:Emit)
    return {'session':string(id),'pid':r.pid,'runtime':r.runtime}
  endif
  if m==#'debug.capabilities' | return {'distantRange':v:false} | endif
  let r=s:sessions[p.session].session
  let s:source=r.source
  call s:Source()
  if m==#'stop' || m==#'debug.control'
    let action=get(p,'action','stop')
    execute get({'continue':'FerretContinue','over':'FerretStepOver','into':'FerretStepInto','out':'FerretStepOut','pause':'FerretPause','stop':'FerretStop'},action)
    return {}
  endif
  if get(p,'generation',r.generation)!=r.generation || get(p,'frame',string(r.frame))!=#string(r.frame)
    throw 'Selected frame or suspension changed'
  endif
  if m==#'debug.bindings'
    let result=[]
    for [path,bound] in items(r.bindings)
      for [line,bp] in items(bound)
        call add(result,{'verified':bp.verified,'requested':{'path':path,'line':str2nr(line)-1},
              \ 'resolved':{'path':path,'line':get(bp,'line',str2nr(line))-1}})
      endfor
    endfor
    return result
  elseif m==#'debug.frames' || m==#'debug.selectFrame'
    FerretStack
    let frames=[]
    for i in range(len(b:ferret_debug_rows))
      let row=b:ferret_debug_rows[i]
      if !has_key(row,'frame') | continue | endif
      let f=row.frame
      if getline(i+1)!=#row.label | throw 'Frame not rendered' | endif
      call add(frames,{'handle':string(f.id),'name':f.name,'position':s:Position(f)})
      if get(p,'target','')==#string(f.id)
        call cursor(i+1,1)
        execute "normal \<CR>"
        call FerretVimDebugWait({-> r.frame==f.id},'frame selection')
        return {'frame':string(r.frame),'position':s:Cursor(r,0)}
      endif
    endfor
    return frames
  elseif m==#'locals' || m==#'debug.scope'
    return s:Scope(r,get(p,'scope','Locals'))
  elseif m==#'debug.expand'
    let root=s:Target(r,p.node)
    let target=empty(p.continuation) ? root : s:Target(r,p.continuation)
    let page=s:Expand(r,target,get(target,'advance',0) ? p.offset : 0)
    if empty(p.continuation)
      let group=filter(copy(page.rows),{_,row -> row.kind==#'group' && tolower(row.name)==#p.view})
      if !empty(group)
        let target=s:Target(r,group[0].handle)
        let page=s:Expand(r,target,0)
      endif
    endif
    if empty(page.next) && get(target.node,'more',0)
      let page.next=s:Observe(r,target.view,target.node).handle
      let s:nodes[page.next].advance=1
    endif
    let page.view={'name':p.view,'count':get(target.node.raw,p.view . 'Variables',v:null)}
    return page
  elseif m==#'debug.evaluate'
    execute 'FerretEvaluate ' . escape(p.expression,'|')
    let node=r.trees.evaluate[0]
    call FerretVimDebugWait({-> !empty(node.error) || has_key(node.raw,'value')},'expression')
    return empty(node.error) ? {'value':s:Observe(r,'evaluate',node)} : {'error':node.error}
  elseif m==#'debug.watch.add'
    execute 'FerretWatch ' . escape(p.expression,'|')
    return {'watch':p.expression}
  elseif m==#'debug.watch.read' || m==#'debug.watch.remove'
    FerretWatches
    let node=filter(copy(r.trees.watches),{_,n -> n.expression==#p.watch})[0]
    call FerretVimDebugWait({-> has_key(node.raw,'value') || !empty(node.error)},'watch')
    if m==#'debug.watch.read' | return {'watch':p.watch,'value':s:Observe(r,'watches',node)} | endif
    call cursor(s:Rendered('watches',node),1)
    normal d
    return {'absent':empty(filter(copy(r.trees.watches),{_,n -> n.expression==#p.watch})) ? v:true : v:false}
  endif
  return FerretVimInspectionDrive(m,p,r,a:Emit)
endfunction

function! FerretVimInspectionDrive(method,p,r,Emit) abort
  let p=a:p
  let r=a:r
  if a:method==#'debug.inspection.dismiss'
    FerretVariables
    close
    return {}
  elseif a:method==#'debug.inspection.release'
    let old=s:held
    if old.id!=#p.id | throw 'Unknown held page' | endif
    let locals=s:Scope(r,'Locals')
    let parent=filter(locals,{_,n -> n.name==#'rows'})[0]
    let item=s:Target(r,parent.handle)
    let page=s:Expand(r,item,0)
    " A processes request orders release before its response on the same pipe.
    let observed={}
    call ferret#runtime#processes({v,e -> extend(observed,{'result':v,'error':e})})
    call FerretVimDebugWait({-> has_key(observed,'result')},'released genuine page response')
    if !empty(observed.error) | throw observed.error | endif
    call a:Emit('inspectionReleased',p.session,old)
    let after=s:Expand(r,item,0)
    return {'snapshots':[{'parent':parent.display,'rows':page.rows},{'parent':parent.display,'rows':after.rows}]}
  endif
  let item=s:Target(r,p.node)
  if a:method==#'debug.inspection.start'
    call writefile([], $EDITORIUM_VIM_HELD_PAGE . '/arm')
  elseif a:method!=#'debug.inspection.expand' | throw 'Unknown inspection action: ' . a:method | endif
  call s:Gesture(item.node,-1)
  if a:method==#'debug.inspection.expand' | return {} | endif
  let file=$EDITORIUM_VIM_HELD_PAGE . '/reply'
  call FerretVimDebugWait({-> filereadable(file)},'intercepted production variables reply')
  let reply=json_decode(join(readfile(file),"\n"))
  let values=reply.result.variables
  if reply.id!=item.node.ticket | throw 'Held a different inspection' | endif
  let s:held={'id':string(reply.id),'sequence':reply.id,'generation':r.generation,'frame':string(r.frame),'node':p.node,
        \ 'rows':len(values),'firstName':values[0].name,'firstDisplay':values[0].value}
  call a:Emit('inspectionHeld',p.session,s:held)
  return s:held
endfunction
