Pod::Spec.new do |s|
  s.name             = 'xiaoqi_core_ios'
  s.version          = '1.1.0'
  s.summary          = 'Embedded Go local music core static library for iOS'
  s.homepage         = 'https://github.com/suxinwl/XiaoQiMusic_BD'
  s.license          = { :type => 'MIT' }
  s.author           = { 'XiaoQi Music' => 'dev@xiaoqi.music' }
  s.source           = { :path => '.' }
  s.platform         = :ios, '14.0'
  s.static_framework = true
  s.source_files     = 'Classes/**/*.{h,m}'
  s.vendored_frameworks = 'Frameworks/XiaoqiCore.xcframework'
  s.libraries        = 'sqlite3', 'resolv'
  s.pod_target_xcconfig = {
    'DEFINES_MODULE' => 'YES',
    'EXCLUDED_ARCHS[sdk=iphonesimulator*]' => 'i386',
  }
  s.user_target_xcconfig = {
    'OTHER_LDFLAGS' => '$(inherited) -Wl,-u,_XiaoqiCoreStart -Wl,-u,_XiaoqiCoreEnsureListener -Wl,-u,_XiaoqiCoreStatus -Wl,-u,_XiaoqiCoreSetLanShare -Wl,-u,_XiaoqiCoreStop -Wl,-u,_XiaoqiCoreFreeString',
  }
end
