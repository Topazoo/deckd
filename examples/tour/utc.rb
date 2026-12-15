#!/usr/bin/env ruby
# A live UTC clock. The bar tracks seconds through the current minute.
require "json"
STDOUT.sync = true

def emit(fields)
  puts JSON.generate({jsonrpc: "2.0"}.merge(fields))
end

def show_clock(now)
  face = {kind: "meter", words: "UTC",
          reading: now.strftime("%H:%M"),
          state: now.strftime("%a %d %b"),
          progress: now.sec / 60.0,
          colors: ["#9D82FF", "#38E8FF"]}
  emit(method: "tiles/set", params: {tile: "clock", keys: [{id: "clock", face: face}]})
end

ready = false
last = nil
loop do
  now = Time.now.utc
  if ready && now.to_i != last
    show_clock(now)
    last = now.to_i
  end
  next unless IO.select([STDIN], nil, nil, ready ? 1 - now.subsec.to_f : nil)
  line = STDIN.gets
  break unless line
  msg = JSON.parse(line)
  case msg["method"]
  when "initialize"
    emit(id: msg["id"], result: {protocol: 1, version: "1.0.0", tiles: ["clock"]})
  when "initialized"
    ready = true
  when "shutdown"
    emit(id: msg["id"], result: nil)
    break
  else
    emit(id: msg["id"], error: {code: -32601, message: "Unknown method"}) if msg.key?("id")
  end
end
