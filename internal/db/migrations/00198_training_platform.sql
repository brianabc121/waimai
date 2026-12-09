-- +goose Up
-- Training manuals, the fifth batch (docs/TRAINING_DESIGN.md §14, §15, Q17,
-- Q18): the writing help (steps from words or a PDF, a quiz from a manual's
-- words) and the platform's templates a merchant copies into its library.

-- the platform's switch for the writing help (§14): off until the platform
-- turns it on; a merchant may ask ai_day times a day
CREATE TABLE training_platform (
    id         BOOLEAN PRIMARY KEY DEFAULT true CHECK (id),
    ai_on      BOOLEAN NOT NULL DEFAULT false,
    ai_model   TEXT NOT NULL DEFAULT 'claude-haiku-5-5' CHECK (ai_model <> '' AND length(ai_model) <= 80),
    ai_day     INT NOT NULL DEFAULT 20 CHECK (ai_day >= 0 AND ai_day <= 500),
    updated_at TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_by BIGINT REFERENCES users(id)
);
INSERT INTO training_platform DEFAULT VALUES;

-- how many times a merchant asked the writing help on a day (a call that
-- failed counts too)
CREATE TABLE training_ai_uses (
    merchant_id BIGINT NOT NULL REFERENCES merchants(id) ON DELETE CASCADE,
    day         DATE NOT NULL,
    n           INT NOT NULL DEFAULT 0,
    PRIMARY KEY (merchant_id, day)
);

-- the platform's templates (§15): written in Chinese, words only
-- ({"steps": [{"title", "body", "points", "timer"}]}), translated with the
-- platform's other texts; countries empty is every country. A merchant's
-- copy is its own: changing a template changes no copy.
CREATE TABLE training_templates (
    id           BIGSERIAL PRIMARY KEY,
    title        TEXT NOT NULL CHECK (length(title) BETWEEN 1 AND 60),
    icon         TEXT NOT NULL DEFAULT '' CHECK (length(icon) <= 8),
    summary      TEXT NOT NULL DEFAULT '' CHECK (length(summary) <= 200),
    countries    TEXT[] NOT NULL DEFAULT '{}',
    doc          JSONB NOT NULL DEFAULT '{"steps": []}',
    status       TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published')),
    sort         INT NOT NULL DEFAULT 0,
    copies       INT NOT NULL DEFAULT 0,
    published_at TIMESTAMPTZ,
    created_by   BIGINT REFERENCES users(id),
    updated_by   BIGINT REFERENCES users(id),
    created_at   TIMESTAMPTZ NOT NULL DEFAULT now(),
    updated_at   TIMESTAMPTZ NOT NULL DEFAULT now()
);

-- the template a manual was copied from
ALTER TABLE training_manuals ADD COLUMN from_template BIGINT REFERENCES training_templates(id) ON DELETE SET NULL;

-- the first eight (§15); the temperatures are the WHO's "five keys", a
-- country's own rules come first
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('洗手和个人卫生', '🧼', '什么时候洗手、怎么洗、穿戴和生病时怎么办。', '{"steps":[{"title":"什么时候要洗手","body":"上班开始、进后厨前、摸过生肉生海鲜和鸡蛋后、上完厕所、摸过垃圾钱手机脸和头发后、打喷嚏咳嗽后、戴手套前，都要洗手。","points":["上完厕所一定要洗手","处理完生的再碰熟的之前要洗手","手套不能代替洗手，戴前先洗"]},{"title":"洗手六步","body":"打湿双手，抹上洗手液，按顺序搓：掌心、手背、指缝、指背、大拇指、指尖，每处都搓到，一共至少 20 秒，再用流动的水冲干净。","points":["用洗手液和流动的水","搓够 20 秒","指缝和指尖最容易漏"],"timer":20},{"title":"擦干","body":"用一次性纸巾或干手机擦干，用纸巾关水龙头。不要在围裙或衣服上擦手。","points":["不在围裙上擦手","用纸巾关水龙头"]},{"title":"穿戴","body":"穿干净的工作服，戴帽子或发网，把头发全部收进去；指甲剪短，不涂指甲油；上班不戴戒指、手链、手表（以店规为准）；手上有伤口要包好再戴手套。","points":["头发全部收进帽子","指甲剪短、不涂指甲油","伤口包好再戴手套"]},{"title":"生病了怎么办","body":"发烧、拉肚子、呕吐，或者手上有化脓的伤口，先告诉店长，不要碰食物，好了再上岗。","points":["先告诉店长","生病不碰食物"]}]}', 'published', 1, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('食品安全和保存温度', '🌡️', '冷藏冷冻温度、生熟分开、煮熟煮透、保温和先进先出。各国标准不同时以当地规定为准。', '{"steps":[{"title":"冷藏和冷冻","body":"冷藏保持 5°C 以下，冷冻保持 -18°C 以下。每天开店时和下午各看一次温度并记下来，超出范围马上告诉店长。","points":["冷藏 5°C 以下","冷冻 -18°C 以下","每天看两次温度并记录"]},{"title":"生熟分开","body":"生肉、生海鲜和熟食、即食的东西分开放：熟的放上层，生的放下层。刀和砧板分开用，切完生的要洗干净消毒才能切熟的。","points":["熟的在上、生的在下","刀和砧板分生熟"]},{"title":"煮熟煮透","body":"肉、禽、蛋、海鲜要煮熟煮透，中心温度到 70°C 以上。用探针温度计量最厚的地方。","points":["中心温度 70°C 以上","量最厚的地方"]},{"title":"保温和放凉","body":"热的保持 60°C 以上；做好的食物在室温下不要放超过 2 小时。要放凉的分成小份、用浅盘，尽快放进冷藏。","points":["热食 60°C 以上","室温不超过 2 小时","分小份尽快冷藏"]},{"title":"先进先出和标签","body":"新到的货放后面，旧的放前面先用。开封的原料和做好的半成品贴标签：名称、日期、谁做的、用到哪天。过期的、包装破了的、闻着不对的直接扔掉，不要尝。","points":["先进先出","开封要贴日期标签","拿不准就扔掉"]}]}', 'published', 2, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('过敏原', '🥜', '常见过敏原、顾客说过敏时怎么记、后厨怎么做、出了状况怎么办。', '{"steps":[{"title":"常见过敏原","body":"常见的有：花生、坚果（核桃、腰果、杏仁等）、牛奶、鸡蛋、鱼、虾蟹贝类、小麦（麸质）、大豆、芝麻。很多酱料里也有，比如沙爹酱有花生、蚝油有贝类、酱油有小麦和大豆。","points":["酱料里也藏着过敏原","不确定就看配料表"]},{"title":"顾客说过敏","body":"顾客说对某样东西过敏，先问清是什么、严不严重，在订单备注里写清楚，并当面告诉后厨。不知道某个商品里有没有，就说“我去确认一下”，不要猜。","points":["写进订单备注","当面告诉后厨","不知道就去确认，不要猜"]},{"title":"后厨怎么做","body":"做过敏单前先洗手，换干净的刀、砧板、锅和用具；不用炸过别的东西的油；单独装好并贴上标记。","points":["换干净的用具","不共用炸油","单独装、贴标记"]},{"title":"出了状况","body":"顾客吃完出现嘴唇肿、呼吸困难、大片起疹子，马上打急救电话并告诉店长，不要让顾客一个人待着。","points":["马上打急救电话","告诉店长、有人陪着"]}]}', 'published', 3, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('开店和收店检查', '🔑', '开店前、营业中和收店时要检查的事，以及怎么交接。', '{"steps":[{"title":"开店前","body":"看冷藏冷冻温度并记录；打开燃气、排风和设备，确认正常；看备料够不够今天用；检查收银机、打印机和零钱；打扫门口和餐区。","points":["记录冰箱温度","设备正常再开火","备料和零钱够用"]},{"title":"营业中","body":"随手清理台面和地面，垃圾满了就倒；每 2 小时看一次冰箱温度和卫生间。","points":["随手清理","每 2 小时看一次"]},{"title":"收店","body":"剩下的食物按规定冷藏或丢弃，冷藏的贴好标签；清洗设备、台面和地面；关火、关燃气总阀、关排风和不用的电器；倒垃圾；锁好门窗。最后一个走的人再检查一遍。","points":["关燃气总阀","剩料贴标签冷藏","最后走的人再看一遍"]},{"title":"交接","body":"把今天的问题记下来：什么坏了、缺什么货、有没有顾客投诉，方便下一班的人接手。","points":["坏了什么、缺什么都写下来"]}]}', 'published', 4, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('收银和交班点钞', '💵', '开班点备用金、收钱、退款授权和交班对账。', '{"steps":[{"title":"开班","body":"开班时和上一班一起点清备用金，金额对上再签字。","points":["一起点，对上再签"]},{"title":"收钱","body":"收现金时把顾客给的钱先放在台面上，找完零再收进抽屉；大面额的钞票看一下真假。线上付款要看到付款成功再出单。","points":["钱先放台面，找零后再收","看到付款成功再出单"]},{"title":"退款和打折","body":"退款、改价、打折都按店里的规定找有权限的人授权，不用别人的账号操作。","points":["按规定授权","不用别人的账号"]},{"title":"交班点钞","body":"交班时在系统里结班，现金按面额点清，和系统的金额核对；多了少了都如实写下来，不要自己补，也不要拿走。","points":["按面额点清","多少都如实记，不自己补"]}]}', 'published', 5, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('骑手送餐规范', '🛵', '取餐核对、路上安全、送达和遇到问题怎么办。', '{"steps":[{"title":"取餐","body":"到店核对订单号、商品数量和备注，检查袋子封好，冷的热的分开放。","points":["核对单号和数量","冷热分开"]},{"title":"路上","body":"遵守交通规则，戴头盔，不闯红灯、不逆行；保温箱关好，汤水类放平。","points":["戴头盔、守交规","汤水放平"]},{"title":"送达","body":"到了先联系顾客，按订单上的门牌和备注送到；放在门口要拍照留痕。现金单当面点清找零。","points":["按备注送达","放门口要拍照"]},{"title":"遇到问题","body":"找不到地址、联系不上顾客、餐撒了，先在工作台联系店里，不要自己处理或扔掉。","points":["先联系店里"]}]}', 'published', 6, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('消防和用电', '🧯', '灭火器在哪、油锅着火、怎么用灭火器、用电安全和撤离。', '{"steps":[{"title":"知道东西在哪","body":"知道店里的灭火器、灭火毯、燃气总阀和安全出口在哪。灭火器每月看一次，压力表的指针要在绿区。","points":["知道灭火器和燃气总阀在哪","每月看压力表"]},{"title":"油锅着火","body":"油锅着火不要用水泼。先关火，用锅盖或灭火毯盖住；还没灭再用灭火器。","points":["不要用水泼","关火，盖锅盖或灭火毯"]},{"title":"用灭火器","body":"拔掉保险销，对准火的根部，压下把手，左右扫。","points":["拔销、对准根部、压把、左右扫"]},{"title":"用电","body":"不用湿手碰插头和开关；插线板不要串着接，不接大功率设备；电线破了、插座发烫马上停用并告诉店长。","points":["不用湿手碰电","插线板不串接"]},{"title":"撤离","body":"火控制不住时大声喊人，带顾客从安全出口离开，打火警电话，不坐电梯。平时安全出口不能堆东西。","points":["安全出口不堆东西","不坐电梯"]}]}', 'published', 7, now());
INSERT INTO training_templates (title, icon, summary, doc, status, sort, published_at) VALUES ('顾客投诉怎么处理', '💬', '先听完、道歉确认、给办法、记下来，线上差评怎么办。', '{"steps":[{"title":"先听完","body":"顾客不满意时，先停下手上的事，认真听完，不打断、不争辩。","points":["不打断、不争辩"]},{"title":"道歉和确认","body":"先说“不好意思，让您不愉快了”，再把问题复述一遍，确认自己理解对了。","points":["先道歉","复述一遍问题"]},{"title":"给办法","body":"按店里的规定给办法：重做、换一份、退款或送券。超出你能决定的，马上请店长来，并告诉顾客大概要等多久。","points":["超出权限马上找店长"]},{"title":"记下来","body":"在系统或交接本记下单号、问题和怎么处理的，店长会看要不要改做法。","points":["记下单号和处理办法"]},{"title":"线上差评","body":"线上的差评不要用个人账号回复，告诉店长，由店里统一回复。","points":["不用个人账号回复"]}]}', 'published', 8, now());

-- +goose Down
DELETE FROM content_translations WHERE branch_id IS NULL AND entity = 'training_tpl';
ALTER TABLE training_manuals DROP COLUMN from_template;
DROP TABLE training_templates;
DROP TABLE training_ai_uses;
DROP TABLE training_platform;
