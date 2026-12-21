package main

/*
#include <stdlib.h>
*/
import "C"

import (
	"encoding/json"
	"strings"
	"unsafe"

	coreruntime "github.com/xiaoqi-music/local-core/runtime"
)

//export XiaoqiCoreStart
func XiaoqiCoreStart(configJSON *C.char) *C.char {
	var cfg coreruntime.StartConfig
	cfg.EnableBackground = true
	if configJSON != nil {
		raw := strings.TrimSpace(C.GoString(configJSON))
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &cfg); err != nil {
				return C.CString(coreruntime.MarshalJSONResponse(coreruntime.EngineStatus{
					OK:    false,
					Error: "invalid config json: " + err.Error(),
				}))
			}
		}
	}
	status, err := coreruntime.Global().Start(cfg)
	if err != nil && status.Error == "" {
		status.OK = false
		status.Error = err.Error()
	}
	return C.CString(coreruntime.MarshalJSONResponse(status))
}

//export XiaoqiCoreEnsureListener
func XiaoqiCoreEnsureListener() *C.char {
	status, err := coreruntime.Global().EnsureListener()
	if err != nil && status.Error == "" {
		status.OK = false
		status.Error = err.Error()
	}
	return C.CString(coreruntime.MarshalJSONResponse(status))
}

//export XiaoqiCoreStatus
func XiaoqiCoreStatus() *C.char {
	status := coreruntime.Global().Status()
	return C.CString(coreruntime.MarshalJSONResponse(status))
}

//export XiaoqiCoreSetLanShare
func XiaoqiCoreSetLanShare(configJSON *C.char) *C.char {
	var req struct {
		Enabled bool `json:"enabled"`
		Port    int  `json:"port"`
	}
	if configJSON != nil {
		raw := strings.TrimSpace(C.GoString(configJSON))
		if raw != "" {
			if err := json.Unmarshal([]byte(raw), &req); err != nil {
				return C.CString(coreruntime.MarshalJSONResponse(map[string]any{
					"ok":    false,
					"error": "invalid lan config json: " + err.Error(),
				}))
			}
		}
	}
	lanStatus, err := coreruntime.Global().SetLanShare(req.Enabled, req.Port)
	if err != nil {
		return C.CString(coreruntime.MarshalJSONResponse(map[string]any{
			"ok":    false,
			"error": err.Error(),
		}))
	}
	return C.CString(coreruntime.MarshalJSONResponse(map[string]any{
		"ok":       true,
		"lanShare": lanStatus,
	}))
}

//export XiaoqiCoreStop
func XiaoqiCoreStop() *C.char {
	status := coreruntime.Global().Stop()
	return C.CString(coreruntime.MarshalJSONResponse(status))
}

//export XiaoqiCoreFreeString
func XiaoqiCoreFreeString(ptr *C.char) {
	if ptr != nil {
		C.free(unsafe.Pointer(ptr))
	}
}

func main() {}
