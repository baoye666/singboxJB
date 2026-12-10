THEOS_PACKAGE_SCHEME = rootless
TARGET := iphone:clang:latest:15.0
ARCHS := arm64

include $(THEOS)/makefiles/common.mk

APPLICATION_NAME = SingBoxJB

SingBoxJB_FILES = \
	app/main.m \
	app/SBModels.m \
	app/SBAppDelegate.m \
	app/SBDaemonClient.m \
	app/SBVPNDetector.m \
	app/SBQRScannerViewController.m \
	app/SBRoutingViewController.m \
	app/SBNodesViewController.m \
	app/SBSubscriptionsViewController.m \
	app/SBConfigViewController.m \
	app/SBMainViewController.m

SingBoxJB_FRAMEWORKS = UIKit Foundation CFNetwork NetworkExtension AVFoundation CoreImage PhotosUI
SingBoxJB_CFLAGS = -fobjc-arc -Iapp -Wall
SingBoxJB_CODESIGN_FLAGS = -Sentitlements/app.plist

include $(THEOS_MAKE_PATH)/application.mk

before-package::
	@if [ -d "$(THEOS_STAGING_DIR)/DEBIAN" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN"; fi
	@if [ -f "$(THEOS_STAGING_DIR)/DEBIAN/postinst" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN/postinst"; fi
	@if [ -f "$(THEOS_STAGING_DIR)/DEBIAN/prerm" ]; then chmod 0755 "$(THEOS_STAGING_DIR)/DEBIAN/prerm"; fi
