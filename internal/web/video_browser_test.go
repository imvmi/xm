package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/chromedp"
	"xm/internal/archive"
)

func TestVideoFullscreenControlsBrowser(t *testing.T) {
	if os.Getenv("XM_BROWSER_TEST") != "1" {
		t.Skip("offline Chrome UI fixture")
	}
	a := testApp(t)
	server := httptest.NewServer(a.Handler())
	defer server.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	alloc, stopAlloc := chromedp.NewExecAllocator(ctx, chromedp.DefaultExecAllocatorOptions[:]...)
	defer stopAlloc()
	browser, stopBrowser := chromedp.NewContext(alloc)
	defer stopBrowser()
	eval := func(js string) bool {
		t.Helper()
		v, err := chromedp.Run(browser, chromedp.Evaluate[bool]("Boolean("+js+")"))
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
	wait := func(js string) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for !eval(js) {
			if time.Now().After(deadline) {
				detail, _ := chromedp.Run(browser, chromedp.Evaluate[string](`JSON.stringify({suppress:videoSuppressClick,fullscreen:!!document.fullscreenElement,expanded:!!expandedVideoShell,video:window.v&&{time:v.currentTime,duration:v.duration,paused:v.paused,ready:v.readyState,error:v.error?.message},recordError:window.recordError,videoError:window.videoError,hit:window.clickHit,load:document.querySelector('.video-load')?.textContent,hidden:document.querySelector('.video-load')?.hidden,source:document.querySelector('video')?.getAttribute('src')})`))
				t.Fatal("UI timed out:", js, detail)
			}
			time.Sleep(20 * time.Millisecond)
		}
	}
	touchClicks := false
	swipe := func(direction string) {
		t.Helper()
		x, y := 0.0, 220.0
		switch direction {
		case "up":
			y = -220
		case "right":
			x, y = 180, 0
		case "left":
			x, y = -140, 0
		}
		if touchClicks {
			for _, kind := range []input.DispatchTouchEventType{input.DispatchTouchEventTypeTouchStart, input.DispatchTouchEventTypeTouchMove, input.DispatchTouchEventTypeTouchEnd} {
				if err := chromedp.Do(browser, chromedp.Func(func(ctx context.Context, target *chromedp.Target) error {
					points := []*input.TouchPoint{}
					if kind != input.DispatchTouchEventTypeTouchEnd {
						posX, posY := 180.0, 400.0
						if kind == input.DispatchTouchEventTypeTouchMove {
							posX += x
							posY += y
						}
						touchID, radius, force := 0.0, 1.0, 1.0
						points = append(points, &input.TouchPoint{X: posX, Y: posY, ID: &touchID, RadiusX: &radius, RadiusY: &radius, Force: &force})
					}
					_, err := cdp.Call(ctx, target, input.DispatchTouchEvent, input.DispatchTouchEventParams{Type: kind, TouchPoints: points})
					return err
				})); err != nil {
					t.Fatal(err)
				}
			}
			return
		}
		if err := chromedp.Do(browser, chromedp.MouseEvent(chromedp.MousePressed, 180, 400, chromedp.ButtonLeft), chromedp.MouseEvent(chromedp.MouseMoved, 180+x, 400+y, chromedp.ButtonLeft), chromedp.MouseEvent(chromedp.MouseReleased, 180+x, 400+y, chromedp.ButtonLeft)); err != nil {
			t.Fatal(err)
		}
	}
	click := func(selector string) {
		t.Helper()
		// Let the compositor receive resized/returned inline geometry before touch hit-testing.
		eval(`(()=>{window.videoFrameReady=false;requestAnimationFrame(()=>requestAnimationFrame(()=>window.videoFrameReady=true));return true})()`)
		wait(`window.videoFrameReady`)
		encoded, _ := json.Marshal(selector)
		point, err := chromedp.Run(browser, chromedp.Evaluate[[]float64](`(()=>{const r=document.querySelector(`+string(encoded)+`).getBoundingClientRect(),x=r.x+r.width/2,y=r.y+r.height/2;window.clickHit={x,y,element:document.elementFromPoint(x,y)?.outerHTML};return [x,y]})()`))
		if err != nil {
			t.Fatal(err)
		}
		action := chromedp.MouseClickXY(point[0], point[1])
		if touchClicks {
			action = chromedp.TapXY(point[0], point[1])
		}
		if err := chromedp.Do(browser, action); err != nil {
			t.Fatal(err)
		}
	}
	if err := chromedp.Do(browser, chromedp.EmulateViewport(1280, 900), chromedp.Navigate(server.URL)); err != nil {
		t.Fatal(err)
	}
	wait(`typeof startTimelineVideo==='function'`)
	// Produce a tiny real moving video entirely offline. No ffmpeg, external
	// fixture downloads, application configuration, or live archive is needed.
	eval(`(()=>{
	 const canvas=document.createElement('canvas');canvas.width=320;canvas.height=180;
	 const context=canvas.getContext('2d'),stream=canvas.captureStream(12),chunks=[];
	 const recorder=new MediaRecorder(stream,{mimeType:'video/mp4'});
	 let frame=0;
	 const draw=()=>{context.fillStyle='#15304b';context.fillRect(0,0,320,180);context.fillStyle='#1d9bf0';context.fillRect(20+(frame++%12)*12,60,70,60);};
	 draw();const timer=setInterval(draw,80);
	 recorder.ondataavailable=e=>chunks.push(e.data);
	 recorder.onerror=e=>window.recordError=String(e.error);
	 recorder.onstop=()=>{clearInterval(timer);stream.getTracks().forEach(t=>t.stop());const reader=new FileReader();reader.onload=()=>window.recordedVideo=reader.result.split(',')[1];reader.readAsDataURL(new Blob(chunks,{type:'video/mp4'}));};
	 recorder.start();setTimeout(()=>recorder.stop(),1600);return true;
	})()`)
	wait(`!!window.recordedVideo`)
	encoded, err := chromedp.Run(browser, chromedp.Evaluate[string](`window.recordedVideo`))
	if err != nil {
		t.Fatal(err)
	}
	payload, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil {
		t.Fatal(err)
	}
	seedCachedMedia(t, a, "200", "video", ".mp4", payload)
	seedCachedMedia(t, a, "100", "video", ".mp4", payload)
	seedCachedMedia(t, a, "90", "video", ".mp4", payload)
	cfg := a.Config()
	cfg.TimelinePageSize = 10
	if err := a.saveConfig(cfg); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 22; i++ {
		if err := a.store.SavePosts("alice", []archive.Post{{ID: fmt.Sprint(150 + i), Username: "alice", Text: "没有视频的中间推文"}}); err != nil {
			t.Fatal(err)
		}
	}
	eval(`(()=>{const sheet=document.styleSheets[0];sheet.insertRule('#posts>.post{min-height:400px}',sheet.cssRules.length);return true})()`)
	password, _ := json.Marshal(testPassword)
	eval(`(()=>{$('username').value='admin';$('password').value=` + string(password) + `;document.querySelector('#login-form button[type=submit]').click();return true})()`)
	wait(`state.authenticated && !state.postsLoading && !!document.querySelector('.video-load')`)
	eval(`(()=>{document.querySelector('video').addEventListener('error',e=>window.videoError=e.target.error?.message);return true})()`)
	// A trusted click should request native fullscreen on desktop Chrome.
	click(".video-load")
	wait(`!!document.fullscreenElement && document.querySelector('video').readyState>=2`)
	eval(`(()=>{window.v=document.querySelector('video');window.originalSource=v.src;return true})()`)
	click(`[data-video-action="play"]`)
	wait(`v.paused && !!expandedVideoShell && !!document.fullscreenElement`)
	// Seek to the end to discover duration for streaming recorder output
	// before exercising our seek UI.
	eval(`(()=>{v.currentTime=1000000;return true})()`)
	wait(`Number.isFinite(v.duration) && v.duration>0 && !v.seeking`)
	eval(`(()=>{const seek=document.querySelector('.video-seek');seek.value=300;seek.dispatchEvent(new Event('input',{bubbles:true}));return true})()`)
	wait(`!v.seeking && Math.abs(v.currentTime/v.duration-.3)<.03`)
	eval(`(()=>{window.savedTime=v.currentTime;return true})()`)
	click("video")
	wait(`!v.paused && !!expandedVideoShell && !!document.fullscreenElement`)
	click("video")
	wait(`v.paused && !!expandedVideoShell && !!document.fullscreenElement`)
	eval(`(()=>{window.savedTime=v.currentTime;window.entryID=history.state.xm;return true})()`)
	if !eval(`history.state.xmViewer`) {
		t.Fatal("expanded video has no history entry")
	}
	swipe("down")
	wait(`!document.fullscreenElement && !expandedVideoShell && !history.state.xmViewer`)
	if !eval(`v===document.querySelector('video') && v.src===window.originalSource && v.paused && Math.abs(v.currentTime-window.savedTime)<.03 && document.body.style.overflow===''`) {
		t.Fatal("fullscreen exit reset the video or left scrolling locked")
	}
	click("video")
	wait(`!!document.fullscreenElement && !!expandedVideoShell`)
	click(`[data-video-action="mute"]`)
	if !eval(`!v.muted && v.paused && !!document.fullscreenElement`) {
		t.Fatal("sound control toggled playback or fullscreen")
	}
	// Browser-initiated fullscreen exit (such as Escape) restores inline state.
	eval(`(()=>{document.exitFullscreen();return true})()`)
	wait(`!expandedVideoShell && !document.fullscreenElement && v.paused && !history.state.xmViewer`)
	// Back only leaves the player, forward does not reopen or trap the page.
	click("video")
	wait(`!!document.fullscreenElement && !!expandedVideoShell && history.state.xmViewer`)
	eval(`(()=>{history.back();return true})()`)
	wait(`!expandedVideoShell && !document.fullscreenElement && !history.state.xmViewer`)
	if !eval(`state.view==='home' && history.state.xm===entryID && v.isConnected && v.src===originalSource && v.currentTime===savedTime && document.body.style.overflow===''`) {
		t.Fatal("back left the timeline or reset the video")
	}
	eval(`(()=>{history.forward();return true})()`)
	wait(`!history.state.xmViewer && !viewerReturning && !expandedVideoShell`)
	for _, width := range []int64{1280, 390} {
		touchClicks = width == 390
		opts := []chromedp.EmulateViewportOption{}
		if touchClicks {
			opts = append(opts, chromedp.EmulateTouch)
		}
		if err := chromedp.Do(browser, chromedp.EmulateViewport(width, 900, opts...)); err != nil {
			t.Fatal(err)
		}
		// Denied/unsupported native fullscreen must still support swipe-to-return.
		eval(`(()=>{v.closest('.video-shell').requestFullscreen=()=>Promise.reject(new Error('fixture: fullscreen denied'));return true})()`)
		for _, theme := range []string{"light", "dark"} {
			eval(fmt.Sprintf(`(()=>{applyArchiveTheme(%q);return true})()`, theme))
			click("video")
			wait(`!!expandedVideoShell && !document.fullscreenElement`)
			if !eval(`(()=>{const r=v.getBoundingClientRect(),controls=document.querySelector('.video-controls').getBoundingClientRect();return Math.abs(r.width-innerWidth)<2 && Math.abs(r.height-innerHeight)<2 && controls.left>=0 && controls.right<=innerWidth && v.currentTime===window.savedTime && v.paused && v.src===window.originalSource && getComputedStyle(document.querySelector('.video-seek')).backgroundColor==='rgba(0, 0, 0, 0)'})()`) {
				t.Fatalf("fallback layout/progress at %d %s", width, theme)
			}
			// The download link is a real same-origin attachment and leaves the player alone.
			eval(`(()=>{window.downloadClicks=0;const link=expandedVideoShell.querySelector('.media-download');link.onclick=()=>{downloadClicks++;};document.addEventListener('click',e=>{if(e.target.closest('.media-download')){window.downloadBlocked=e.defaultPrevented;e.preventDefault();}},{once:true});return true})()`)
			click(".media-download")
			wait(`downloadClicks===1`)
			if !eval(`(()=>{const link=expandedVideoShell.querySelector('.media-download'),r=link.getBoundingClientRect();return !downloadBlocked && link.href===v.src+'&download=1' && r.right<=innerWidth && r.right>innerWidth-40 && r.top<40 && v.paused})()`) {
				t.Fatal("download control was blocked, misplaced or affected playback")
			}
			if dir := os.Getenv("XM_UI_SCREENSHOT_DIR"); dir != "" {
				shot, err := chromedp.Run(browser, chromedp.CaptureScreenshot())
				if err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, fmt.Sprintf("video-fullscreen-%s-%d.png", theme, width)), shot, 0600); err != nil {
					t.Fatal(err)
				}
			}
			if touchClicks {
				eval(`(()=>{window.savedMuted=v.muted;return true})()`)
				click(`[data-video-action="mute"]`)
				if !eval(`v.muted!==window.savedMuted && v.paused && !!expandedVideoShell`) {
					t.Fatal("touch control was missed or toggled twice")
				}
				click(`[data-video-action="mute"]`)
			}
			click("video")
			wait(`!v.paused && !!expandedVideoShell`)
			click("video")
			wait(`v.paused && !!expandedVideoShell`)
			eval(`(()=>{window.savedTime=v.currentTime;return true})()`)
			// Horizontal swipes seek without exiting or triggering a stray tap.
			eval(`(()=>{window.hints=[];window.hintWatch=new MutationObserver(()=>{const h=expandedVideoShell?.querySelector('.video-seek-hint');if(h&&!h.hidden)hints.push(h.textContent)});hintWatch.observe(v.closest('.video-shell'),{subtree:true,attributes:true,childList:true});v.currentTime=0;return true})()`)
			wait(`!v.seeking && v.currentTime===0`)
			swipe("right")
			wait(`!v.seeking && v.currentTime>0`)
			if !eval(`v.paused && !!expandedVideoShell && v.style.transform==='' && expandedVideoShell.querySelector('.video-seek-hint').hidden`) {
				t.Fatal("seek gesture toggled playback, moved the video or closed fullscreen")
			}
			wait(`hints.some(text=>text.includes('+'))`)
			eval(`(()=>{hintWatch.disconnect();v.currentTime=v.duration*.9;return true})()`)
			wait(`!v.seeking`)
			eval(`(()=>{window.beforeSwipe=v.currentTime;return true})()`)
			swipe("left")
			wait(`!v.seeking && v.currentTime<beforeSwipe`)
			if !eval(`v.paused && !!expandedVideoShell`) {
				t.Fatal("left swipe toggled playback or closed fullscreen")
			}
			// The speed menu applies immediately, and dismissing it does not toggle playback.
			click(`[data-video-action="speed"]`)
			if !eval(`(()=>{const r=expandedVideoShell.querySelector('.video-speed-menu').getBoundingClientRect();return r.width>0 && r.left>=0 && r.right<=innerWidth})()`) {
				t.Fatalf("speed menu missing or clipped at %d", width)
			}
			click("video")
			if !eval(`v.paused && !!expandedVideoShell && expandedVideoShell.querySelector('.video-speed-menu').hidden`) {
				t.Fatal("dismissing the speed menu toggled playback")
			}
			click(`[data-video-action="speed"]`)
			click(`[data-rate="1.5"]`)
			if !eval(`v.playbackRate===1.5 && v.paused && expandedVideoShell.querySelector('.video-speed-menu').hidden && expandedVideoShell.querySelector('.video-speed').textContent==='1.5x'`) {
				t.Fatal("speed selection was not applied")
			}
			eval(`(()=>{window.savedTime=v.currentTime;return true})()`)
			if theme == "light" {
				swipe("down")
			} else {
				eval(`(()=>{history.back();return true})()`)
			}
			wait(`!expandedVideoShell && !history.state.xmViewer && !viewerReturning && state.view==='home' && history.state.xm===entryID`)
			if !eval(`(()=>{const r=v.getBoundingClientRect();return Math.abs(r.width/r.height-16/9)<.05 && v.paused && v.currentTime===window.savedTime})()`) {
				t.Fatal("inline video did not return to the reserved slot")
			}
		}
	}
	click(`[data-video-action="play"]`)
	wait(`!v.paused && !expandedVideoShell`)
	click("video")
	wait(`!!expandedVideoShell && !v.paused`)
	// Prefetch crosses the two text-heavy pages before the swipe. The next
	// video is prepared silently, and its existing element is promoted.
	wait(`state.postIDs.size===25 && document.querySelector('[data-post-id="100"] video')?.dataset.prefetch==='true'`)
	eval(`(()=>{window.preparedVideo=document.querySelector('[data-post-id="100"] video');window.entries=history.length;return true})()`)
	if !eval(`preparedVideo.hidden && preparedVideo.paused && preparedVideo.preload==='metadata'`) {
		t.Fatal("speculative video became visible or played")
	}
	swipe("up")
	wait(`!!expandedVideoShell && expandedVideoShell!==v.closest('.video-shell') && state.postIDs.size===25`)
	wait(`expandedVideoShell.querySelector('video').readyState>=2 && !expandedVideoShell.querySelector('video').paused`)
	if !eval(`preparedVideo.playbackRate===1.5 && expandedVideoShell.querySelector('video')===preparedVideo && !preparedVideo.dataset.prefetch && !preparedVideo.hidden && v.paused && expandedVideoShell.closest('[data-post-id]').dataset.postId==='100' && document.body.style.overflow==='hidden'`) {
		t.Fatal("next video did not preserve timeline order")
	}
	eval(`(()=>{window.lastShell=expandedVideoShell;return true})()`)
	swipe("up")
	wait(`!videoSwipePending && !!expandedVideoShell && expandedVideoShell!==lastShell && expandedVideoShell.closest('[data-post-id]').dataset.postId==='90'`)
	eval(`(()=>{window.lastShell=expandedVideoShell;return true})()`)
	swipe("up")
	wait(`!videoSwipePending && expandedVideoShell===lastShell`)
	if !eval(`history.state.xmViewer && history.state.xm===entryID && history.length===entries`) {
		t.Fatal("moving between videos added or dropped a history entry")
	}
	eval(`(()=>{location.hash='archive';return true})()`)
	wait(`state.view==='archive' && !expandedVideoShell && v.paused && !v.getAttribute('src') && document.body.style.overflow===''`)

	// Going back steps over the closed player to the timeline itself.
	eval(`(()=>{history.back();return true})()`)
	wait(`state.view==='home' && !history.state.xmViewer && history.state.xm===entryID && !expandedVideoShell && !state.postsLoading`)

	// Save independent playback preferences through the actual settings form.
	eval(`(()=>{location.hash='settings';return true})()`)
	wait(`state.view==='settings' && state.settings?.timeline_page_size===10 && $('timeline-page-size').value==='10'`)
	eval(`(()=>{$('settings-tab-display').click();$('video-auto-next').checked=true;$('video-timeline-autoplay').checked=true;$('video-loop').checked=true;$('media-preload-mode').value='off';$('archive-display-form').requestSubmit();return true})()`)
	wait(`state.settings.video_auto_next===true && state.settings.video_timeline_autoplay===true && state.settings.video_loop===true && state.settings.media_preload_mode==='off'`)
	eval(`(()=>{location.hash='home';return true})()`)
	wait(`state.view==='home' && !state.postsLoading && document.querySelector('video')?.readyState>=2 && !document.querySelector('video').paused`)
	if !eval(`!expandedVideoShell && document.querySelector('video').muted && document.querySelector('video').loop && state.postIDs.size===10`) {
		detail, _ := chromedp.Run(browser, chromedp.Evaluate[string](`JSON.stringify({expanded:!!expandedVideoShell,muted:document.querySelector('video').muted,loop:document.querySelector('video').loop,count:state.postIDs.size,settings:state.settings})`))
		t.Fatal("viewport autoplay changed fullscreen, mute, loop or pagination", detail)
	}
	eval(`(()=>{window.autoFirst=document.querySelector('video');window.scrollTo(0,1200);return true})()`)
	wait(`autoFirst.paused`)
	eval(`(()=>{window.scrollTo(0,0);return true})()`)
	wait(`!autoFirst.paused`)
	// A background tab pauses and restores viewport playback.
	eval(`(()=>{Object.defineProperty(document,'hidden',{configurable:true,value:true});document.dispatchEvent(new Event('visibilitychange'));return true})()`)
	wait(`autoFirst.paused`)
	eval(`(()=>{delete document.hidden;document.dispatchEvent(new Event('visibilitychange'));return true})()`)
	wait(`!autoFirst.paused`)
	eval(`(()=>{$('image-dialog').showModal();return true})()`)
	wait(`autoFirst.paused`)
	eval(`(()=>{$('image-dialog').close();return true})()`)
	wait(`!autoFirst.paused`)
	// A user pause survives scrolling away and returning.
	eval(`(()=>{autoFirst.closest('.video-shell').querySelector('[data-video-action="play"]').click();window.scrollTo(0,1200);return true})()`)
	wait(`autoFirst.paused`)
	eval(`(()=>{window.scrollTo(0,0);return true})()`)
	wait(`timelineVideoSlots.get(autoFirst.closest('.video-slot'))>=.5`)
	if !eval(`autoFirst.paused`) {
		t.Fatal("scrolling resumed a manually paused video")
	}
	// Automatic fullscreen advance traverses text-only pages even with prefetch off.
	eval(`(()=>{autoFirst.closest('.video-shell').requestFullscreen=()=>Promise.reject(new Error('fixture'));autoFirst.click();autoFirst.currentTime=0;playTimelineVideo(autoFirst);return true})()`)
	if !eval(`!!expandedVideoShell && !autoFirst.loop`) {
		t.Fatal("fullscreen auto-next did not override looping")
	}
	wait(`expandedVideoShell?.closest('[data-post-id]').dataset.postId==='100' && !expandedVideoShell.querySelector('video').paused && state.postIDs.size===25`)
	wait(`expandedVideoShell?.closest('[data-post-id]').dataset.postId==='90' && !videoSwipePending`)
	wait(`expandedVideoShell?.querySelector('video').ended && !videoSwipePending`)
	if !eval(`expandedVideoShell.closest('[data-post-id]').dataset.postId==='90'`) {
		t.Fatal("last video wrapped instead of stopping")
	}
	// Disable both switches and verify the timeline returns to click-to-play.
	eval(`(()=>{location.hash='settings';return true})()`)
	wait(`state.view==='settings' && !expandedVideoShell`)
	eval(`(()=>{$('settings-tab-display').click();$('video-auto-next').checked=false;$('video-timeline-autoplay').checked=false;$('archive-display-form').requestSubmit();return true})()`)
	wait(`state.settings.video_auto_next===false && state.settings.video_timeline_autoplay===false`)
	eval(`(()=>{location.hash='home';return true})()`)
	wait(`state.view==='home' && !state.postsLoading`)
	if !eval(`document.querySelector('video').paused && !document.querySelector('video').getAttribute('src')`) {
		t.Fatal("disabled viewport autoplay loaded a video")
	}
	// Preload is an independent persisted preference, even with viewer prefetch off.
	eval(`(()=>{location.hash='settings';return true})()`)
	wait(`state.view==='settings' && $('video-timeline-autoplay').checked===false`)
	eval(`(()=>{$('settings-tab-display').click();$('video-timeline-preload').checked=true;$('archive-display-form').requestSubmit();return true})()`)
	wait(`state.settings.video_timeline_preload===true && state.settings.video_timeline_autoplay===false && state.settings.media_preload_mode==='off'`)
	eval(`(()=>{location.hash='home';return true})()`)
	wait(`state.view==='home' && !state.postsLoading && document.querySelector('video')?.dataset.prefetch==='timeline' && document.querySelector('video').readyState>=1`)
	if !eval(`document.querySelector('video').paused && document.querySelector('video').hidden && !expandedVideoShell`) {
		t.Fatal("preload alone started playback")
	}
	eval(`(()=>{window.preloaded=document.querySelector('video');window.preloadedSource=preloaded.getAttribute('src');document.querySelector('.video-load').click();return true})()`)
	wait(`!!expandedVideoShell && !preloaded.paused`)
	if !eval(`preloaded.getAttribute('src')===preloadedSource && !preloaded.dataset.prefetch && !timelinePreloadedVideos.has(preloaded)`) {
		t.Fatal("playback did not claim the preloaded source")
	}
	eval(`(()=>{location.hash='archive';return true})()`)
	wait(`state.view==='archive' && !expandedVideoShell && timelinePreloadedVideos.size===0 && !preloaded.getAttribute('src')`)
	// The detail page must not trap the fallback player below the bottom navigation
	// or anchor it to the scrolled feed instead of the viewport.
	if err := chromedp.Do(browser, chromedp.EmulateViewport(390, 844, chromedp.EmulateTouch)); err != nil {
		t.Fatal(err)
	}
	eval(`(()=>{Element.prototype.requestFullscreen=()=>Promise.reject(new Error('fixture: fullscreen denied'));location.hash='post/200';return true})()`)
	wait(`state.focusPost==='200' && !state.postsLoading && !!document.querySelector('[data-post-id="200"] .video-load') && $('thread-replies-status')`)
	eval(`(()=>{$('posts').style.paddingBottom='1200px';window.scrollTo(0,90);document.querySelector('[data-post-id="200"] .video-load').click();return true})()`)
	wait(`!!expandedVideoShell && scrollY>0 && expandedVideoShell.querySelector('video').readyState>=2`)
	if dir := os.Getenv("XM_UI_SCREENSHOT_DIR"); dir != "" {
		shot, err := chromedp.Run(browser, chromedp.CaptureScreenshot())
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "video-detail-390.png"), shot, 0600); err != nil {
			t.Fatal(err)
		}
	}
	if !eval(`(()=>{const r=expandedVideoShell.getBoundingClientRect(),nav=document.querySelector('.sidebar nav').getBoundingClientRect();return Math.abs(r.top)<1 && Math.abs(r.left)<1 && Math.abs(r.height-innerHeight)<2 && nav.height>0 && expandedVideoShell.contains(document.elementFromPoint(nav.x+nav.width/2,nav.y+nav.height/2))})()`) {
		t.Fatal("detail page player is covered by navigation or misplaced after scrolling")
	}
}
