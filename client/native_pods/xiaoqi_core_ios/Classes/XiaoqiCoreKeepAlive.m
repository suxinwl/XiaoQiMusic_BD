#import <Foundation/Foundation.h>

extern char* XiaoqiCoreStart(const char* configJSON);
extern char* XiaoqiCoreEnsureListener(void);
extern char* XiaoqiCoreStatus(void);
extern char* XiaoqiCoreSetLanShare(const char* configJSON);
extern char* XiaoqiCoreStop(void);
extern void  XiaoqiCoreFreeString(char* ptr);

__attribute__((used))
static void* const kXiaoqiCoreExportedSymbols[] = {
    (void*)XiaoqiCoreStart,
    (void*)XiaoqiCoreEnsureListener,
    (void*)XiaoqiCoreStatus,
    (void*)XiaoqiCoreSetLanShare,
    (void*)XiaoqiCoreStop,
    (void*)XiaoqiCoreFreeString,
};

@interface XiaoqiCoreKeepAlive : NSObject
+ (const void* const*)exportedSymbols;
@end

@implementation XiaoqiCoreKeepAlive
+ (const void* const*)exportedSymbols {
    return kXiaoqiCoreExportedSymbols;
}
@end
