Pod::Spec.new do |s|
  s.name             = 'xiaoqi_core_macos'
  s.version          = '1.1.0'
  s.summary          = 'Embedded Go local music core dynamic library for macOS'
  s.homepage         = 'https://github.com/suxinwl/XiaoQiMusic_BD'
  s.license          = { :type => 'MIT' }
  s.author           = { 'XiaoQi Music' => 'dev@xiaoqi.music' }
  s.source           = { :path => '.' }
  s.platform         = :osx, '12.0'
  s.preserve_paths   = 'Frameworks/libxiaoqi_core.dylib'
end
